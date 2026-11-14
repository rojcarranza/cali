package install

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rojcarranza/cali/internal/gitx"
	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/render"
	"github.com/rojcarranza/cali/internal/source"
	"github.com/rojcarranza/cali/internal/store"
)

// userManifestFile is the file of a skills repo that lists skills, which cali
// reads leniently when it looks a skill up (ADR 0013).
const userManifestFile = "cali.yaml"

// candidate is one place a skill name can be loaded from.
type candidate struct {
	skill manifest.Skill // what cali.yaml will record
	spec  source.Spec    // the skill's repo, folder and ref
	from  string         // the sources entry that led here
}

func (c candidate) key() string {
	return c.spec.URL + "//" + strings.Trim(c.spec.Path, "/") + "@" + c.spec.Ref
}

// openedSource is a configured skills repo, fetched.
type openedSource struct {
	raw    string
	spec   source.Spec
	repo   *gitx.Repo
	commit string
}

func (d Deps) warnf(format string, a ...any) {
	if d.Warn != nil {
		_, _ = fmt.Fprintf(d.Warn, format+"\n", a...)
	}
}

// setBase records the tree folder now holds. The record is only a hint, so a
// failure to write it is a warning and never stops a folder change under way.
func (d Deps) setBase(folder, tree string) {
	if err := store.SetBase(d.Dirs.Data, folder, tree); err != nil {
		d.warnf("warning: could not record the version of %s: %v", render.Sanitize(folder), err)
	}
}

// delBase forgets the record for a folder Cali removed; a failure is a warning, as for setBase.
func (d Deps) delBase(folder string) {
	if err := store.DelBase(d.Dirs.Data, folder); err != nil {
		d.warnf("warning: could not forget the version of %s: %v", render.Sanitize(folder), err)
	}
}

// lookupSkill finds name in the skills repos of m.Sources, or in d.From alone:
// first in their skill folders, then in the list a repo's own cali.yaml keeps.
// Several different places stop the load and ask for --from. d must already
// point at the global scope sc.
func lookupSkill(ctx context.Context, d Deps, m manifest.Manifest, name string) (candidate, map[string]*gitx.Repo, error) {
	opts := source.Options{AllowFile: d.AllowFileScheme}
	srcs := m.Sources
	if d.From != "" {
		srcs = []string{d.From}
	}
	if len(srcs) == 0 {
		return candidate{}, nil, fmt.Errorf("%s is not in your skills and no skills repo is set up; run cali setup <repo> first, or cali find %s", name, name)
	}
	var opens []openedSource
	repos := map[string]*gitx.Repo{}
	var firstErr error
	for _, raw := range srcs {
		spec, err := source.ParseWith(raw, opts)
		if err != nil {
			return candidate{}, nil, err
		}
		repo, err := openFetch(ctx, d, spec)
		var commit string
		if err == nil {
			commit, err = repo.Resolve(spec.Ref)
		}
		if err != nil {
			d.warnf("warning: skills repo %s: %s", render.Sanitize(raw), render.Sanitize(err.Error()))
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		repos[spec.URL] = repo
		opens = append(opens, openedSource{raw, spec, repo, commit})
	}
	if len(opens) == 0 {
		return candidate{}, nil, firstErr
	}

	var found []candidate
	add := func(c candidate) {
		if !slices.ContainsFunc(found, func(o candidate) bool { return o.key() == c.key() }) {
			found = append(found, c)
		}
	}
	for _, o := range opens { // 1. the repo's skill folders
		paths, err := pickPaths(o.repo, o.commit, o.spec, AddRequest{})
		if err != nil {
			continue // a repo that only keeps a list has no folders to find
		}
		for _, p := range paths {
			if installName(o.spec, p) == name {
				add(candidate{
					skill: manifest.Skill{Source: manifestSource(o.raw, o.spec, p), Ref: o.spec.Ref},
					spec:  source.Spec{URL: o.spec.URL, Path: p, Ref: o.spec.Ref},
					from:  o.raw,
				})
			}
		}
	}
	// A copy that a repo commits for its own use only counts when neither a
	// real folder nor a list entry has the name.
	var copies []candidate
	for _, c := range found {
		if isInstalledCopy(c.spec.Path) {
			copies = append(copies, c)
		}
	}
	found = slices.DeleteFunc(found, func(c candidate) bool { return isInstalledCopy(c.spec.Path) })
	if len(found) == 0 { // 2. the list in the repo's own cali.yaml, at the refs it pins
		for _, o := range opens {
			data, err := o.repo.ReadFile(o.commit, userManifestFile)
			if err != nil {
				continue
			}
			lm, warns, err := manifest.ParseLenient(data, opts)
			if err != nil {
				warns = []string{err.Error()}
			}
			for _, w := range warns {
				d.warnf("warning: %s %s: %s", render.Sanitize(o.raw), userManifestFile, render.Sanitize(w))
			}
			sk, ok := lm.Skills[name]
			if !ok {
				continue
			}
			sspec, err := source.ParseWith(sk.Source, opts)
			if err != nil {
				continue
			}
			c := candidate{from: o.raw}
			if sspec.URL == source.Here { // the list's own repo
				ref := sk.Ref
				if ref == "" {
					ref = o.spec.Ref
				}
				p := strings.Trim(sspec.Path, "/")
				c.skill = manifest.Skill{Source: manifestSource(o.raw, o.spec, p), Ref: ref}
				c.spec = source.Spec{URL: o.spec.URL, Path: p, Ref: ref}
			} else {
				c.skill = manifest.Skill{Source: sk.Source, Ref: sk.Ref}
				c.spec = source.Spec{URL: sspec.URL, Path: strings.Trim(sspec.Path, "/"), Ref: sk.EffectiveRef(sspec)}
			}
			add(c)
		}
	}
	if len(found) == 0 {
		found = copies
	}
	switch len(found) {
	case 0:
		return candidate{}, nil, fmt.Errorf("no skill named %s in your skills repos (%s); try: cali find %s", render.Sanitize(name), render.Sanitize(strings.Join(srcs, ", ")), render.Sanitize(name))
	case 1:
		return found[0], repos, nil
	}
	// --from takes a skills repo, or repo//path when one repo holds the name twice.
	byRepo := map[string]int{}
	for _, c := range found {
		byRepo[c.from]++
	}
	froms := make([]string, len(found))
	for i, c := range found {
		froms[i] = render.Sanitize(c.from)
		if byRepo[c.from] > 1 {
			froms[i] = render.Sanitize(c.skill.Source)
		}
	}
	return candidate{}, nil, fmt.Errorf("%s is in several places: %s; pick one with --from <repo> (or <repo>//<path> when one repo holds it twice)", render.Sanitize(name), strings.Join(froms, ", "))
}

// recordLoaded pins c as an on-demand skill: it stores the pristine copy,
// then writes the lock and cali.yaml of sc, which is created when missing.
func recordLoaded(ctx context.Context, d Deps, sc scope, m manifest.Manifest, l lock.Lock, name string, c candidate, repos map[string]*gitx.Repo) (manifest.Manifest, lock.Lock, error) {
	opts := source.Options{AllowFile: d.AllowFileScheme}
	repo := repos[c.spec.URL]
	if repo == nil {
		var err error
		if repo, err = openFetch(ctx, d, c.spec); err != nil {
			return m, l, err
		}
	}
	commit, err := repo.Resolve(c.spec.Ref)
	if err != nil {
		return m, l, err
	}
	p := strings.Trim(c.spec.Path, "/")
	tree, t, err := exportSkill(repo, commit, p, name)
	if err != nil {
		return m, l, err
	}
	if err := store.Put(d.Dirs.Data, tree, t); err != nil {
		return m, l, fmt.Errorf("store pristine copy of %s: %w", name, err)
	}
	if m.Skills == nil {
		m.Skills = map[string]manifest.Skill{}
	}
	sk := c.skill
	sk.Load = manifest.LoadOnDemand
	m.Skills[name] = sk
	l.Skills[name] = lock.Entry{Source: c.spec.URL, Path: p, Ref: c.spec.Ref, Commit: LockCommit(repo, commit), Tree: tree}
	if err := os.MkdirAll(filepath.Dir(sc.manifest), 0o755); err != nil {
		return m, l, err
	}
	// The manifest goes first: an entry without a lock entry is pinned again by
	// the next sync, while a lock entry without an entry would be dropped.
	if err := manifest.WriteWith(sc.manifest, m, opts); err != nil {
		return m, l, err
	}
	if err := lock.Write(sc.lockPath, l); err != nil {
		return m, l, err
	}
	out := d.Stdout
	if out == nil {
		out = io.Discard
	}
	_, _ = fmt.Fprintf(out, "recorded %s (%s) from %s as load: on-demand in %s\n", name, shortCommit(commit), render.Sanitize(sk.Source), render.Sanitize(sc.manifest))
	return m, l, nil
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// LoadIsGlobal reports whether Load or Unload would use the global scope for
// every one of names (ADR 0013), which is when both WSL homes apply.
func LoadIsGlobal(d Deps, names []string) bool {
	for _, n := range names {
		if !scopeFor(d, n).Global {
			return false
		}
	}
	return len(names) > 0
}

func isInstalledCopy(p string) bool {
	p = "/" + p + "/"
	return strings.Contains(p, "/.claude/skills/") || strings.Contains(p, "/.github/skills/")
}
