package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/source"
)

// SelfSkillName is the name of cali's own skill (the /cali skill).
const SelfSkillName = "cali"

// SetupRequest is one `cali setup` invocation.
type SetupRequest struct {
	Repo string // the skills repo to add to sources:
	Self string // spec of cali's own skill; empty skips installing it
}

// SetupResult is what Setup did.
type SetupResult struct {
	Manifest      string // the global cali.yaml
	SourceAdded   bool   // Repo was not in sources: yet
	Created       bool   // cali.yaml did not exist
	SelfInstalled bool
}

// Setup makes Repo one of the skills repos that cali load looks in: it adds
// Repo to sources: in the global cali.yaml, which it creates when missing, and
// installs cali's own skill. A second run with the same Repo changes nothing
// (ADR 0013). Saving the Windows home is the caller's job.
func Setup(ctx context.Context, d Deps, req SetupRequest) (SetupResult, error) {
	opts := source.Options{AllowFile: d.AllowFileScheme}
	if _, err := source.ParseWith(req.Repo, opts); err != nil {
		return SetupResult{}, err
	}
	d.Global = true
	sc, err := resolveScope(d, true)
	if err != nil {
		return SetupResult{}, err
	}
	if err := checkScopeFiles(sc); err != nil {
		return SetupResult{}, err
	}
	res := SetupResult{Manifest: sc.manifest}
	m, err := manifest.ReadWith(sc.manifest, opts)
	if errors.Is(err, os.ErrNotExist) {
		res.Created = true
		m, err = manifest.Manifest{Version: 1, Targets: slices.Clone(defaultTargets), Skills: map[string]manifest.Skill{}}, nil
	}
	if err != nil {
		return res, err
	}
	if !slices.Contains(m.Sources, req.Repo) {
		m.Sources = append(m.Sources, req.Repo)
		res.SourceAdded = true
	}
	if res.SourceAdded || res.Created {
		if err := os.MkdirAll(filepath.Dir(sc.manifest), 0o755); err != nil {
			return res, err
		}
		if err := manifest.WriteWith(sc.manifest, m, opts); err != nil {
			return res, err
		}
	}
	out := d.Stdout
	if out == nil {
		out = io.Discard
	}
	if res.SourceAdded {
		_, _ = fmt.Fprintf(out, "added %s to sources in %s\n", req.Repo, sc.manifest)
	} else {
		_, _ = fmt.Fprintf(out, "%s is already in sources in %s\n", req.Repo, sc.manifest)
	}
	if _, ok := m.Skills[SelfSkillName]; !ok && req.Self != "" {
		if _, err := Add(ctx, d, AddRequest{Spec: req.Self, Global: true}); err != nil {
			return res, fmt.Errorf("install the cali skill: %w", err)
		}
		res.SelfInstalled = true
	}
	return res, nil
}
