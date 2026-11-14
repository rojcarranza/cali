package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rojcarranza/cali/internal/backup"
	"github.com/rojcarranza/cali/internal/gitx"
	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/render"
	"github.com/rojcarranza/cali/internal/skillfs"
	"github.com/rojcarranza/cali/internal/skillstate"
	"github.com/rojcarranza/cali/internal/source"
	"github.com/rojcarranza/cali/internal/store"
	"github.com/rojcarranza/cali/internal/targets"
)

// Action is one thing Sync did or reports.
type Action struct {
	Kind   string // installed, updated, adopted, kept, base-lost, ref changed or skipped
	Name   string
	Target string // empty for base-lost and ref changed
	Detail string // for kept: modified or unmanaged; for ref changed: the hint; for skipped: the reason
}

func (a Action) String() string {
	switch {
	case a.Kind == "skipped":
		return a.Name + ": skipped: " + a.Detail
	case a.Target == "" && a.Detail != "":
		return a.Kind + " " + a.Name + ": " + a.Detail
	case a.Target == "":
		return a.Kind + " " + a.Name
	case a.Detail != "":
		return fmt.Sprintf("%s %s (%s): %s", a.Kind, a.Name, a.Target, a.Detail)
	default:
		return fmt.Sprintf("%s %s (%s)", a.Kind, a.Name, a.Target)
	}
}

// ErrSkipped is returned, after everything else was done, when a skill was
// skipped because its upstream folder cannot be installed (or, from update,
// because it is not locked).
var ErrSkipped = errors.New("one or more skills were skipped")

// pruneStale removes, in every target of the scope, the folder of each skill
// that cali.lock still has but the manifest dropped. A folder is removed only
// when it is a real directory identical to the locked pristine copy, and only
// after a backup; anything else is reported as kept.
func pruneStale(d Deps, sc scope, l lock.Lock, stale []string, rep *Report) error {
	for _, n := range stale {
		base, haveBase, err := store.Get(d.Dirs.Data, l.Skills[n].Tree)
		if err != nil {
			return err
		}
		for _, tg := range targets.Names() {
			if d.Targets != nil && !slices.Contains(d.Targets, tg) {
				continue // --target limits prune too
			}
			dir, err := targets.Dir(tg, sc.scope, sc.root, d.Dirs.Home)
			if err != nil {
				return err
			}
			if sc.scope == targets.Project {
				if err := noSymlinks(sc.root, dir); err != nil {
					return err
				}
			}
			final := filepath.Join(dir, n)
			fi, err := os.Lstat(final)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !fi.IsDir() { // a symlink or file is never ours to delete
				rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: n, Target: tg, Detail: "not a folder"})
				continue
			}
			have, err := skillfs.ReadDir(final)
			if err != nil || !haveBase || !skillfs.Equal(have, base) {
				rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: n, Target: tg, Detail: "modified"})
				continue
			}
			p, err := backup.Save(d.Dirs.Data, n, have, nil)
			if err != nil {
				return fmt.Errorf("back up %s: %w", final, err)
			}
			old, err := MoveAside(final, os.Rename)
			if err != nil {
				return err
			}
			if now, err := skillfs.ReadDir(old); err != nil || !skillfs.SameBytes(now, have) {
				_ = os.Rename(old, final)
				return fmt.Errorf("%s changed while it was being pruned; not removing it", final)
			}
			if err := os.RemoveAll(old); err != nil {
				return fmt.Errorf("remove %s (moved to %s): %w", final, old, err)
			}
			d.delBase(final)
			rep.Actions = append(rep.Actions, Action{Kind: "pruned", Name: n, Target: tg, Detail: "backup " + p})
		}
	}
	return nil
}

// Report is what Sync did.
type Report struct{ Actions []Action }

// Sync makes the scope's target folders match cali.lock (d.Global picks the
// scope). Manifest skills missing from the lock are resolved and locked; lock
// entries no longer in the manifest are dropped. With frozen, either case is
// an error and nothing is written. Apart from prune, Sync never deletes or overwrites a folder:
// a folder that differs is reported and left alone. A skill whose upstream folder
// fails validation, or whose ref or folder is gone upstream before it is locked,
// is reported as skipped, with its lock entry and folders left as they were;
// the rest is done and Sync then returns ErrSkipped.
func Sync(ctx context.Context, d Deps, frozen bool) (Report, error) {
	opts := source.Options{AllowFile: d.AllowFileScheme}
	out := d.Stdout
	if out == nil {
		out = io.Discard
	}
	sc, err := resolveScope(d, d.Global)
	if err != nil {
		return Report{}, err
	}
	d.Manifest = sc.manifest // openFetch reuses this scope, not a second symlink lookup
	if err := checkScopeFiles(sc); err != nil {
		return Report{}, err
	}
	m, err := manifest.ReadWith(sc.manifest, opts)
	noManifest := errors.Is(err, os.ErrNotExist)
	if noManifest {
		m, err = manifest.Manifest{Version: 1, Skills: map[string]manifest.Skill{}}, nil
	}
	if err != nil {
		return Report{}, err
	}
	m = m.Restrict(d.Targets)
	l, err := lock.Read(sc.lockPath)
	if err != nil {
		return Report{}, err
	}
	if noManifest && len(l.Skills) > 0 {
		// Treating it as empty would drop every lock entry.
		return Report{}, fmt.Errorf("%s not found but %s has skills; restore the manifest first", sc.manifest, sc.lockPath)
	}

	// A lock entry counts only if it matches the manifest's source and path;
	// otherwise a committed lock could point sync at another origin. A ref
	// change alone is left to update, which keeps the merge base.
	var names, missing, stale, refChanged, sourceChanged []string
	specs := map[string]source.Spec{}
	refs := map[string]string{}
	for n, s := range m.Skills {
		names = append(names, n)
		spec, err := source.ParseWith(s.Source, opts)
		if err != nil {
			return Report{}, fmt.Errorf("skill %s: %w", n, err)
		}
		ref := s.EffectiveRef(spec)
		specs[n], refs[n] = spec, ref
		e, ok := l.Skills[n]
		switch skillstate.LockOf(e, ok, spec, ref, opts) {
		case skillstate.LockNone:
			missing = append(missing, n)
		case skillstate.LockSourceChanged:
			sourceChanged = append(sourceChanged, n)
		case skillstate.LockRefChanged:
			refChanged = append(refChanged, n)
		}
	}
	repos := map[string]*gitx.Repo{}
	fetch := func(spec source.Spec) (*gitx.Repo, error) {
		if r, ok := repos[spec.URL]; ok {
			return r, nil
		}
		r, err := openFetch(ctx, d, spec)
		if err == nil {
			repos[spec.URL] = r
		}
		return r, err
	}
	// A same-repo lock entry falls behind when the skill changes in a commit
	// that does not also move the lock; it is reported, and update moves it.
	var behind []string
	head := "" // HEAD of the manifest's repository, resolved once
	for n, spec := range specs {
		if spec.URL != source.Here || slices.Contains(missing, n) || slices.Contains(refChanged, n) || slices.Contains(sourceChanged, n) {
			continue
		}
		repo, err := fetch(spec)
		if err != nil {
			return Report{}, err
		}
		if head == "" {
			if head, err = repo.Resolve(""); err != nil {
				return Report{}, fmt.Errorf("skill %s: %w", n, err)
			}
		}
		tree, err := repo.TreeSHA(head, l.Skills[n].Path)
		if err != nil && !errors.Is(err, gitx.ErrNotFound) {
			return Report{}, fmt.Errorf("skill %s: %w", n, err)
		}
		if tree != l.Skills[n].Tree { // a folder gone from HEAD is behind too
			behind = append(behind, n)
		}
	}
	for n := range l.Skills {
		if _, ok := m.Skills[n]; !ok {
			stale = append(stale, n)
		}
	}
	slices.Sort(names)
	slices.Sort(behind)
	slices.Sort(missing)
	slices.Sort(stale)
	slices.Sort(refChanged)
	slices.Sort(sourceChanged)
	if frozen && (len(missing) > 0 || len(stale) > 0 || len(refChanged) > 0 || len(sourceChanged) > 0 || len(behind) > 0) {
		var why []string
		if len(missing) > 0 {
			why = append(why, "not locked: "+strings.Join(missing, ", "))
		}
		if len(sourceChanged) > 0 {
			why = append(why, "source or path changed in the manifest, run cali remove and cali add: "+strings.Join(sourceChanged, ", "))
		}
		if len(refChanged) > 0 {
			why = append(why, "ref changed in the manifest, run cali update --apply: "+strings.Join(refChanged, ", "))
		}
		if len(stale) > 0 {
			why = append(why, "no longer in the manifest: "+strings.Join(stale, ", "))
		}
		if len(behind) > 0 {
			why = append(why, "locked tree is behind the repo, run cali update: "+strings.Join(behind, ", "))
		}
		return Report{}, fmt.Errorf("%s needs changes (%s); run sync without --frozen", sc.lockPath, strings.Join(why, "; "))
	}

	newL := lock.Lock{Version: l.Version, Skills: map[string]lock.Entry{}}
	for n, e := range l.Skills {
		if _, ok := m.Skills[n]; ok && !slices.Contains(missing, n) {
			newL.Skills[n] = e
		}
	}

	var rep Report
	trees := map[string]skillfs.Tree{} // pristine tree per skill that can be checked
	// skip reports a skill whose upstream folder cannot be installed; its lock
	// entry and folders stay as they were.
	skip := func(n string, err error) {
		if e, ok := l.Skills[n]; ok {
			newL.Skills[n] = e
		}
		rep.Actions = append(rep.Actions, Action{Kind: "skipped", Name: n, Detail: render.Sanitize(err.Error())})
	}
	for _, n := range names {
		spec := specs[n]
		if slices.Contains(refChanged, n) {
			// Lock entry, pristine copy and folders stay as they are.
			rep.Actions = append(rep.Actions, Action{Kind: "ref changed", Name: n, Detail: skillstate.Table[skillstate.RefChanged].WhyFor(n)})
			continue
		}
		if slices.Contains(sourceChanged, n) {
			// Never relock to another origin or drop the entry: the old one still says where the folders came from.
			rep.Actions = append(rep.Actions, Action{Kind: "skipped", Name: n, Detail: skillstate.Table[skillstate.SourceChanged].WhyFor(n)})
			continue
		}
		if slices.Contains(missing, n) {
			repo, err := fetch(spec)
			if err != nil {
				return Report{}, err
			}
			ref := refs[n]
			commit, err := repo.Resolve(ref)
			if errors.Is(err, gitx.ErrNotFound) {
				skip(n, err)
				continue
			}
			if err != nil {
				return Report{}, fmt.Errorf("skill %s: %w", n, err)
			}
			p := strings.Trim(spec.Path, "/")
			tree, t, err := exportSkill(repo, commit, p, n)
			if errors.Is(err, skillfs.ErrInvalid) || errors.Is(err, gitx.ErrNotFound) {
				skip(n, err)
				continue
			}
			if err != nil {
				return Report{}, err
			}
			if err := store.Put(d.Dirs.Data, tree, t); err != nil {
				return Report{}, fmt.Errorf("store pristine copy of %s: %w", n, err)
			}
			newL.Skills[n] = lock.Entry{Source: spec.URL, Path: p, Ref: ref, Commit: LockCommit(repo, commit), Tree: tree}
			trees[n] = t
			continue
		}
		if slices.Contains(behind, n) {
			rep.Actions = append(rep.Actions, Action{Kind: "outdated", Name: n, Detail: "run cali update"})
		}
		e := l.Skills[n]
		t, ok, err := store.Get(d.Dirs.Data, e.Tree)
		if err != nil {
			return Report{}, fmt.Errorf("pristine copy of %s: %w", n, err)
		}
		if !ok {
			repo, err := fetch(spec) // the manifest's origin, which e.Source was checked to equal
			if err != nil {
				return Report{}, err
			}
			if !repo.HasLocked(e.Commit, e.Tree) {
				rep.Actions = append(rep.Actions, Action{Kind: "base-lost", Name: n})
				continue
			}
			tree := e.Tree
			if !repo.Local() { // a local entry has no commit: its tree SHA names its content
				if tree, err = repo.TreeSHA(e.Commit, e.Path); err != nil {
					return Report{}, err
				}
				if tree != e.Tree {
					return Report{}, fmt.Errorf("skill %s: tree at commit %s is %s, but the lock says %s", n, e.Commit, tree, e.Tree)
				}
			}
			et, err := exportTree(repo, tree, n) // only after the check: no blobs fetched for a mismatched tree
			if errors.Is(err, skillfs.ErrInvalid) {
				skip(n, err)
				continue
			}
			if err != nil {
				return Report{}, err
			}
			if err := store.Put(d.Dirs.Data, tree, et); err != nil {
				return Report{}, fmt.Errorf("store pristine copy of %s: %w", n, err)
			}
			t = et
		}
		trees[n] = t
	}

	// Check every target folder before writing any.
	type job struct {
		name, target, final string
		t                   skillfs.Tree
		replace             skillfs.Tree // set: an unedited folder of an older version, backed up and replaced
		isReplace           bool
	}
	var jobs []job
	for _, n := range names {
		t, ok := trees[n]
		if !ok {
			continue // base-lost, ref changed or source changed
		}
		if m.Skills[n].OnDemand() {
			continue // pinned and stored; cali load copies it into the skills folders
		}
		fresh := slices.Contains(missing, n)
		tgs := m.TargetsFor(n)
		if len(tgs) == 0 && d.Targets != nil {
			continue // not installed for the chosen --target
		}
		if len(tgs) == 0 {
			return Report{}, fmt.Errorf("skill %s: no targets: set targets in %s", n, sc.manifest)
		}
		var skillJobs []job
		var skillActs []Action
		unmanaged := false
		for _, tg := range tgs {
			dir, err := targets.Dir(tg, sc.scope, sc.root, d.Dirs.Home)
			if err != nil {
				return Report{}, err
			}
			if sc.scope == targets.Project {
				if err := noSymlinks(sc.root, dir); err != nil {
					return Report{}, err
				}
			}
			final := filepath.Join(dir, n)
			lockTree := ""
			if !fresh {
				lockTree = l.Skills[n].Tree
			}
			f, err := skillstate.Inspect(d.Dirs.Data, final, lockTree)
			if err != nil {
				return Report{}, fmt.Errorf("skill %s: %w", n, err)
			}
			if fresh && f.Fact == skillstate.FolderPresent { // nothing locked yet: compare with upstream
				f.Fact = skillstate.FolderEdited
				if f.Odd == "" && skillfs.Equal(f.Tree, t) {
					f.Fact = skillstate.FolderSame
				}
			}
			lf := skillstate.LockMatches
			if fresh {
				lf = skillstate.LockNone
			}
			st := skillstate.Of(skillstate.Facts{Lock: lf, Pristine: true, Folder: f.Fact})
			rule := skillstate.Table[st]
			switch {
			case st == skillstate.Missing:
				skillJobs = append(skillJobs, job{name: n, target: tg, final: final, t: t})
			case st == skillstate.Unlocked && fresh: // the same bytes as upstream
				skillActs = append(skillActs, Action{Kind: "adopted", Name: n, Target: tg})
			case st == skillstate.Foreign:
				// Same rule as add: an unmanaged folder that differs is never taken over.
				rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: n, Target: tg, Detail: rule.WhyFor(n)})
				unmanaged = true
			case st == skillstate.Behind && rule.Acts[skillstate.Sync] == skillstate.Fix: // behind the lock with no edits: bring it forward
				skillJobs = append(skillJobs, job{name: n, target: tg, final: final, t: t, replace: f.Tree, isReplace: true})
			case st == skillstate.Modified:
				rep.Actions = append(rep.Actions, Action{Kind: "kept", Name: n, Target: tg, Detail: "modified"})
			}
		}
		if unmanaged {
			// The skill stays unlocked and is not installed or adopted anywhere this run.
			delete(newL.Skills, n)
			continue
		}
		jobs = append(jobs, skillJobs...)
		rep.Actions = append(rep.Actions, skillActs...)
	}

	rename := d.Rename
	if rename == nil {
		rename = os.Rename
	}
	var made []string
	rollback := func() {
		for _, dir := range made {
			_ = os.RemoveAll(dir) // created by this Sync; best effort
		}
	}
	for _, j := range jobs {
		if j.isReplace {
			p, err := replaceBehind(d.Dirs.Data, j.name, j.final, j.replace, j.t, rename)
			if err != nil {
				rollback()
				return Report{}, err
			}
			rep.Actions = append(rep.Actions, Action{Kind: "updated", Name: j.name, Target: j.target, Detail: "behind, no edits; backup " + p})
		} else {
			if err := place(j.final, j.t, rename); err != nil {
				rollback()
				return Report{}, err
			}
			made = append(made, j.final)
			rep.Actions = append(rep.Actions, Action{Kind: "installed", Name: j.name, Target: j.target})
		}
		d.setBase(j.final, newL.Skills[j.name].Tree)
	}

	if d.Prune {
		if err := pruneStale(d, sc, l, stale, &rep); err != nil {
			rollback()
			return Report{}, err
		}
	}

	if !bytes.Equal(newL.Marshal(), l.Marshal()) {
		if err := os.MkdirAll(filepath.Dir(sc.lockPath), 0o755); err != nil {
			rollback()
			return Report{}, err
		}
		if err := lock.Write(sc.lockPath, newL); err != nil {
			rollback()
			return Report{}, err
		}
	}
	skipped := false
	for _, a := range rep.Actions {
		_, _ = fmt.Fprintln(out, a.String())
		skipped = skipped || a.Kind == "skipped"
	}
	if skipped {
		return rep, ErrSkipped
	}
	return rep, nil
}

// replaceBehind swaps an unedited folder of an older version for t: it backs
// the folder up, moves it aside, places t and removes the old folder. A folder
// that changed after the check is put back and nothing is lost.
func replaceBehind(dataDir, name, final string, have, t skillfs.Tree, rename func(string, string) error) (string, error) {
	p, err := backup.Save(dataDir, name, have, nil)
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", final, err)
	}
	old, err := MoveAside(final, rename)
	if err != nil {
		return "", err
	}
	if now, err := skillfs.ReadDir(old); err != nil || !skillfs.SameBytes(now, have) {
		_ = rename(old, final)
		return "", fmt.Errorf("%s changed while it was being updated; left as is, run cali sync again", final)
	}
	if err := place(final, t, rename); err != nil {
		if rerr := rename(old, final); rerr != nil {
			return "", errors.Join(err, fmt.Errorf("restore %s failed, the previous folder is at %s: %w", final, old, rerr))
		}
		return "", err
	}
	if err := os.RemoveAll(old); err != nil {
		return p, fmt.Errorf("remove %s (moved to %s): %w", final, old, err)
	}
	return p, nil
}
