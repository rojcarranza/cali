package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"

	"github.com/spf13/cobra"

	skilldeps "github.com/rojcarranza/cali/internal/deps"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/render"
	"github.com/rojcarranza/cali/internal/skillfs"
	"github.com/rojcarranza/cali/internal/skillstate"
	"github.com/rojcarranza/cali/internal/source"
	"github.com/rojcarranza/cali/internal/status"
	"github.com/rojcarranza/cali/internal/store"
	"github.com/rojcarranza/cali/internal/targets"
)

type catalogRow struct {
	Scope       string   `json:"scope,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Load        string   `json:"load"` // always or on-demand
	Loaded      bool     `json:"loaded"`
	State       string   `json:"state"` // the label status shows: ok, modified, behind, ...
	Requires    []string `json:"requires"`
	Source      string   `json:"source"`
}

// catalogRows lists the manifest skills of s. The description and requires
// come from the pristine copy of the locked tree, so an on-demand skill that
// is not loaded is described too. A skill that is not locked or whose
// pristine copy is gone has an empty description, with a warning on warn.
func catalogRows(s state, dataDir string, warn io.Writer) ([]catalogRow, error) {
	names := make([]string, 0, len(s.m.Skills))
	for n := range s.m.Skills {
		names = append(names, n)
	}
	sort.Strings(names)
	rows := []catalogRow{}
	for _, n := range names {
		sk := s.m.Skills[n]
		r := catalogRow{Name: n, Load: "always", Requires: []string{}, Source: sk.Source}
		if sk.OnDemand() {
			r.Load = manifest.LoadOnDemand
		}
		var fm skillfs.Frontmatter
		if e, ok := s.l.Skills[n]; !ok {
			_, _ = fmt.Fprintf(warn, "warning: %s: not locked, run cali sync\n", render.Sanitize(n))
		} else if t, have, err := store.Get(dataDir, e.Tree); err != nil {
			return nil, fmt.Errorf("pristine copy of %s: %w", n, err)
		} else if !have {
			_, _ = fmt.Fprintf(warn, "warning: %s: no pristine copy, run cali sync\n", render.Sanitize(n))
		} else {
			for _, f := range t {
				if f.Path == "SKILL.md" {
					fm, _ = skillfs.ParseFrontmatter(f.Data)
				}
			}
		}
		r.Description = fm.Description
		if req := skilldeps.Requires(sk, fm); req != nil {
			r.Requires = req
		}
		lockFact, lockTree := skillstate.LockNone, ""
		if e, ok := s.l.Skills[n]; ok {
			lockTree = e.Tree
			lockFact = skillstate.LockMatches
			if spec, err := source.ParseWith(sk.Source, source.Options{AllowFile: allowFileScheme}); err == nil {
				lockFact = skillstate.LockOf(e, true, spec, sk.EffectiveRef(spec), source.Options{AllowFile: allowFileScheme})
			}
		}
		r.State = string(status.OK)
		for _, tg := range s.m.TargetsFor(n) {
			base, err := targets.Dir(tg, s.loc.Scope, s.loc.Root, s.home)
			if err != nil {
				return nil, err
			}
			fo, err := skillstate.Inspect(dataDir, filepath.Join(base, n), lockTree)
			if err != nil {
				return nil, err
			}
			if fo.Fact != skillstate.FolderNone {
				r.Loaded = true
			}
			// The same state status and load name, so "loaded" and "modified" are never
			// a surprise to each other: a modified folder is loaded, and says so.
			st := skillstate.Of(skillstate.Facts{Lock: lockFact, Pristine: fo.Pristine, Folder: fo.Fact, OnDemand: sk.OnDemand()})
			if l := skillstate.Table[st].Label; l != string(status.OK) && l != string(status.OnDemand) && r.State == string(status.OK) {
				r.State = l
			}
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func newCatalogCmd(out io.Writer, global *bool) *cobra.Command {
	var asJSON, all bool
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "List every skill in cali.yaml with its description and whether it is loaded",
		Long: "List every skill in cali.yaml with its description, whether it loads always or on demand, " +
			"and whether it is loaded now. It reads only cali.lock and the pristine store: no fetch, no write. " +
			"An agent reads it to pick skills for a use case, then runs cali load.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if all && manifestPath != "" {
				return errors.New("-a lists both scopes and cannot be used with --manifest")
			}
			scopes := []bool{*global}
			if all {
				scopes = []bool{false, true}
			}
			d, err := deps(out)
			if err != nil {
				return err
			}
			states, err := loadScopes(d, scopes, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			rows := []catalogRow{}
			for _, s := range states {
				rs, err := catalogRows(s, d.Dirs.Data, cmd.ErrOrStderr())
				if err != nil {
					return err
				}
				if all {
					for i := range rs {
						rs[i].Scope = scopeName(isGlobal(s))
					}
				}
				rows = append(rows, rs...)
			}
			mode := render.ModeFor(isTTY(out), asJSON)
			if mode == render.JSON {
				return render.WriteJSON(out, struct {
					Skills []catalogRow `json:"skills"`
				}{rows})
			}
			t := render.Table{Header: []string{"NAME", "LOAD", "LOADED", "STATE", "DESCRIPTION"}}
			if all {
				t.Header = append([]string{"SCOPE"}, t.Header...)
			}
			for _, r := range rows {
				loaded := "no"
				if r.Loaded {
					loaded = "yes"
				}
				cells := []string{r.Name, r.Load, loaded, r.State, r.Description}
				if all {
					cells = append([]string{r.Scope}, cells...)
				}
				t.Rows = append(t.Rows, cells)
			}
			t.Render(out, mode)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "list project and global skills")
	return cmd
}
