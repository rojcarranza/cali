package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/install"
	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/merge"
	"github.com/rojcarranza/cali/internal/store"
)

// moveLock makes the lock pin what upstream holds now, with its stored copy,
// without touching any folder: what another home or machine does.
func (f fx) moveLock(t *testing.T) SkillPlan {
	t.Helper()
	sp := f.plan(t).Skills[0]
	if sp.Outcome == UpToDate {
		t.Fatal("upstream did not move")
	}
	if err := store.Put(f.d.Dirs.Data, sp.ToTree, sp.theirs); err != nil {
		t.Fatal(err)
	}
	l := f.lock(t)
	e := l.Skills[f.name]
	e.Commit, e.Tree = sp.lockCommit, sp.ToTree
	l.Skills[f.name] = e
	loc, err := install.Locate(f.d, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Write(loc.LockPath, l); err != nil {
		t.Fatal(err)
	}
	return sp
}

// CALI-19 machine 1, fault 1: the lock is ahead of an unedited folder; update
// brings the folder to the lock instead of saying "up to date".
func TestUpdateBringsUneditedBehindFolderToLock(t *testing.T) {
	f := setup(t, "x", map[string]string{"SKILL.md": skillMD("x", lines("line", 1, 6))})
	f.upstream(t, map[string]string{"SKILL.md": skillMD("x", lines("new", 1, 6))})
	sp := f.moveLock(t)
	p := f.plan(t)
	if p.Skills[0].Outcome == UpToDate {
		t.Fatal("a folder behind the lock was planned as up to date")
	}
	if _, err := f.apply(t, Options{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(f.local, "SKILL.md")); got != skillMD("x", lines("new", 1, 6)) {
		t.Fatalf("folder not at the locked version: %q", got)
	}
	if b, _, _ := store.GetBase(f.d.Dirs.Data, f.local); b != sp.ToTree {
		t.Fatalf("recorded base = %s, want %s", b, sp.ToTree)
	}
}

// Fault 2: the next upstream change after a folder fell behind. The old
// upstream text must not be read as a local edit.
func TestOldUneditedFolderIsNotAConflictOnNextUpstreamChange(t *testing.T) {
	f := setup(t, "x", map[string]string{"SKILL.md": skillMD("x", lines("line", 1, 12))})
	f.upstream(t, map[string]string{"SKILL.md": skillMD("x", lines("two", 1, 12))})
	f.moveLock(t)
	f.upstream(t, map[string]string{"SKILL.md": skillMD("x", lines("three", 1, 12))})
	p := f.plan(t)
	if n := p.Conflicts(); n != 0 {
		t.Fatalf("%d conflict(s): old upstream text was taken for a local edit", n)
	}
	if _, err := f.apply(t, Options{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(f.local, "SKILL.md")); got != skillMD("x", lines("three", 1, 12)) {
		t.Fatalf("folder = %q", got)
	}
}

// Fault 3: an edited folder behind the lock (the other home of a two-homes
// run) is still planned from the version it was written from, so its
// conflict is shown and --resolve finds it.
func TestEditedFolderBehindLockStillResolves(t *testing.T) {
	f := codeReview(t) // folder edited from version one; upstream is at two
	f.moveLock(t)      // the lock moves on without this folder
	p := f.plan(t)
	if p.Skills[0].Outcome == UpToDate {
		t.Fatal("an edited folder behind the lock was planned as up to date")
	}
	if len(p.Skills[0].Targets) != 1 || p.Conflicts() == 0 {
		t.Fatalf("conflicts = %d, want the edit to conflict with version two", p.Conflicts())
	}
	for _, fd := range p.Skills[0].Targets[0].Files {
		if fd.Action == merge.Conflicted && fd.Path != "SKILL.md" {
			t.Fatalf("unexpected conflict in %s", fd.Path)
		}
	}
	if _, err := f.apply(t, Options{Resolve: map[string]string{f.name + ":SKILL.md": "theirs"}}, nil); err != nil {
		t.Fatalf("resolve command failed: %v", err)
	}
	if got := read(t, filepath.Join(f.local, "SKILL.md")); !strings.Contains(got, "new 1") {
		t.Fatalf("folder = %q", got)
	}
	if _, err := os.Stat(f.local); err != nil {
		t.Fatal(err)
	}
}
