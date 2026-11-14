package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/skillfs"
	"github.com/rojcarranza/cali/internal/source"
	"github.com/rojcarranza/cali/internal/store"
	"github.com/rojcarranza/cali/internal/targets"
)

// loadFolder is one skill folder Load or Unload looks at.
type loadFolder struct {
	name, target, final string
	pristine            skillfs.Tree
	tree                string // tree SHA of pristine
}

// scopeFor picks where name is looked for. Without -g and --manifest it is
// the project when the project's cali.yaml names the skill, else the global
// scope, so "cali load x" works from any folder (ADR 0013). A project
// manifest that cannot be read keeps the project, so its error is shown.
func scopeFor(d Deps, name string) Deps {
	if d.Global || d.Manifest != "" {
		return d
	}
	sc, err := resolveScope(d, false)
	if err != nil { // the cwd is the home folder: there is no project here
		d.Global = true
		return d
	}
	m, err := manifest.ReadWith(sc.manifest, source.Options{AllowFile: d.AllowFileScheme})
	switch {
	case errors.Is(err, os.ErrNotExist):
		d.Global = true
	case err != nil:
	default:
		if _, ok := m.Skills[name]; !ok {
			d.Global = true
		}
	}
	return d
}

// loadFolders resolves names against the manifest and lock of their scope and
// returns the folder of each skill in each of its targets, with the locked
// pristine copy. A name that the global cali.yaml does not list is looked up
// in the skills repos and recorded first when record is set (Load); Unload
// never fetches. Otherwise it reads only local files.
func loadFolders(ctx context.Context, d Deps, names []string, needOnDemand, record bool) ([]loadFolder, error) {
	var out []loadFolder
	for _, n := range names {
		fs, err := folderFor(ctx, scopeFor(d, n), n, needOnDemand, record)
		if err != nil {
			return nil, err
		}
		out = append(out, fs...)
	}
	return out, nil
}

func folderFor(ctx context.Context, d Deps, n string, needOnDemand, record bool) ([]loadFolder, error) {
	opts := source.Options{AllowFile: d.AllowFileScheme}
	sc, err := resolveScope(d, d.Global)
	if err != nil {
		return nil, err
	}
	if err := checkScopeFiles(sc); err != nil {
		return nil, err
	}
	lookup := record && d.Global
	m, err := manifest.ReadWith(sc.manifest, opts)
	if errors.Is(err, os.ErrNotExist) && lookup {
		m, err = manifest.Manifest{Version: 1, Targets: slices.Clone(defaultTargets), Skills: map[string]manifest.Skill{}}, nil
	}
	if err != nil {
		return nil, err
	}
	l, err := lock.Read(sc.lockPath)
	if err != nil {
		return nil, err
	}
	if _, ok := m.Skills[n]; !ok {
		if !lookup {
			return nil, fmt.Errorf("%s is not in %s", n, sc.manifest)
		}
		d.Manifest, d.Global = sc.manifest, true // a same-repo source is found through this scope
		c, repos, err := lookupSkill(ctx, d, m, n)
		if err != nil {
			return nil, err
		}
		if m, l, err = recordLoaded(ctx, d, sc, m, l, n, c, repos); err != nil {
			return nil, err
		}
	}
	m = m.Restrict(d.Targets)
	sk := m.Skills[n]
	if needOnDemand && !sk.OnDemand() {
		return nil, fmt.Errorf("%s is not load: on-demand; sync installs it, so unload would be undone. Set load: on-demand in %s first", n, sc.manifest)
	}
	e, ok := l.Skills[n]
	if !ok {
		return nil, fmt.Errorf("%s is not locked; run cali sync first", n)
	}
	t, have, err := store.Get(d.Dirs.Data, e.Tree)
	if err != nil {
		return nil, fmt.Errorf("pristine copy of %s: %w", n, err)
	}
	if !have {
		return nil, fmt.Errorf("no pristine copy of %s; run cali sync first", n)
	}
	var out []loadFolder
	for _, tg := range m.TargetsFor(n) {
		dir, err := targets.Dir(tg, sc.scope, sc.root, d.Dirs.Home)
		if err != nil {
			return nil, err
		}
		if sc.scope == targets.Project {
			if err := noSymlinks(sc.root, dir); err != nil {
				return nil, err
			}
		}
		out = append(out, loadFolder{n, tg, filepath.Join(dir, n), t, e.Tree})
	}
	return out, nil
}

// finish prints the actions and returns ErrSkipped when one was kept.
func finish(d Deps, rep Report, err error) (Report, error) {
	if err != nil {
		return rep, err
	}
	out := d.Stdout
	if out == nil {
		out = io.Discard
	}
	kept := false
	for _, a := range rep.Actions {
		_, _ = fmt.Fprintln(out, a.String())
		kept = kept || a.Kind == "kept"
	}
	if kept {
		return rep, ErrSkipped
	}
	return rep, nil
}

// Load copies the pinned, pristine copy of each named manifest skill into its
// target folders (ADR 0011). A folder that already equals the pristine copy is
// reported as loaded; a different one is kept, never overwritten, and Load
// then returns ErrSkipped. The detail of a loaded action is the folder path.
func Load(ctx context.Context, d Deps, names []string) (Report, error) {
	fs, err := loadFolders(ctx, d, names, false, true)
	if err != nil {
		return Report{}, err
	}
	rename := d.Rename
	if rename == nil {
		rename = os.Rename
	}
	var rep Report
	for _, f := range fs {
		fi, err := os.Lstat(f.final)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if err := place(f.final, f.pristine, rename); err != nil {
				return rep, err
			}
			if err := store.SetBase(d.Dirs.Data, f.final, f.tree); err != nil {
				return rep, err
			}
			rep.Actions = append(rep.Actions, Action{Kind: "loaded", Name: f.name, Target: f.target, Detail: f.final})
		case err != nil:
			return rep, err
		default:
			same := false
			if fi.IsDir() { // a symlink is never IsDir, so it counts as differing
				have, rerr := skillfs.ReadDir(f.final)
				same = rerr == nil && skillfs.Equal(have, f.pristine)
			}
			if same {
				rep.Actions = append(rep.Actions, Action{Kind: "already loaded", Name: f.name, Target: f.target, Detail: f.final})
			} else {
				rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: f.name, Target: f.target, Detail: "modified"})
			}
		}
	}
	return finish(d, rep, nil)
}

// Unload removes the target folders of each named on-demand skill. Only a
// folder with no edits to the stored copy it was written from is removed (ADR
// 0014); an edited folder is kept
// and Unload then returns ErrSkipped. A folder that is not there is reported
// as not loaded.
func Unload(ctx context.Context, d Deps, names []string) (Report, error) {
	fs, err := loadFolders(ctx, d, names, true, false)
	if err != nil {
		return Report{}, err
	}
	var rep Report
	for _, f := range fs {
		fi, err := os.Lstat(f.final)
		if errors.Is(err, os.ErrNotExist) {
			rep.Actions = append(rep.Actions, Action{Kind: "not loaded", Name: f.name, Target: f.target})
			continue
		}
		if err != nil {
			return rep, err
		}
		have, rerr := skillfs.ReadDir(f.final)
		edited := true
		if fi.IsDir() && rerr == nil {
			b, err := store.FolderBase(d.Dirs.Data, f.final, have, f.tree)
			if err != nil {
				return rep, err
			}
			edited = b.Edited
		}
		if edited {
			rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: f.name, Target: f.target, Detail: "modified"})
			continue
		}
		old, err := MoveAside(f.final, os.Rename)
		if err != nil {
			return rep, err
		}
		if now, err := skillfs.ReadDir(old); err != nil || !skillfs.SameBytes(now, have) {
			_ = os.Rename(old, f.final)
			return rep, fmt.Errorf("%s changed while it was being unloaded; not removing it", f.final)
		}
		if err := os.RemoveAll(old); err != nil {
			return rep, fmt.Errorf("remove %s (moved to %s): %w", f.final, old, err)
		}
		if err := store.DelBase(d.Dirs.Data, f.final); err != nil {
			return rep, err
		}
		rep.Actions = append(rep.Actions, Action{Kind: "unloaded", Name: f.name, Target: f.target})
	}
	return finish(d, rep, nil)
}
