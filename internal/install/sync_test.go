package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/skillfs"
	"github.com/rojcarranza/cali/internal/source"
	"github.com/rojcarranza/cali/internal/store"
)

func addX(t *testing.T, e env, r string) {
	t.Helper()
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t *testing.T, p string, m manifest.Manifest) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.WriteWith(p, m, source.Options{AllowFile: true}); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func hasAction(rep Report, kind, name, target, detail string) bool {
	for _, a := range rep.Actions {
		if a.Kind == kind && a.Name == name && a.Target == target && a.Detail == detail {
			return true
		}
	}
	return false
}

func TestSyncFromLockOnFreshMachine(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	want := readTree(t, filepath.Join(r, "skills", "x"))
	lockPath := filepath.Join(e.project, "cali.lock")
	lockBefore := readFile(t, lockPath)
	// Upstream moves on; sync must install the locked commit, not the new head.
	write(t, r, "skills/x/SKILL.md", skillMD("x")+"newer\n")
	git(t, r, "commit", "-q", "-am", "two")
	// Fresh machine: no data, no cache, no installed folders.
	for _, d := range []string{e.deps.Dirs.Data, e.deps.Dirs.Cache, filepath.Join(e.project, ".claude")} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(e.project, ".claude", "skills", "x")
	if !skillfs.Equal(readTree(t, installed), want) {
		t.Fatal("installed folder differs from the locked tree")
	}
	l, err := lock.Read(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get(e.deps.Dirs.Data, l.Skills["x"].Tree); err != nil || !ok {
		t.Fatalf("pristine not rebuilt: ok=%v err=%v", ok, err)
	}
	if readFile(t, lockPath) != lockBefore {
		t.Fatal("lock changed")
	}
	if !hasAction(rep, "installed", "x", "claude", "") || !strings.Contains(out.String(), "installed x (claude)\n") {
		t.Fatalf("report = %+v, out = %q", rep, out.String())
	}

	// A second sync has nothing to do.
	out.Reset()
	if rep, err := Sync(context.Background(), e.deps, true); err != nil || len(rep.Actions) != 0 || out.Len() != 0 {
		t.Fatalf("second sync: rep=%+v err=%v out=%q", rep, err, out.String())
	}
}

func TestSyncFrozenFailsWhenLockNeedsChange(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	mPath, lockPath := filepath.Join(e.project, "cali.yaml"), filepath.Join(e.project, "cali.lock")

	// A manifest entry missing from the lock.
	m := readManifest(t, mPath)
	m.Skills["y"] = manifest.Skill{Source: fileURL(r) + "//skills/y"}
	writeManifest(t, mPath, m)
	lockBefore := readFile(t, lockPath)
	_, err := Sync(context.Background(), e.deps, true)
	if err == nil || !strings.Contains(err.Error(), "y") || !strings.Contains(err.Error(), "--frozen") {
		t.Fatalf("err = %v, want frozen error naming y", err)
	}
	if readFile(t, lockPath) != lockBefore || exists(filepath.Join(e.project, ".claude", "skills", "y")) {
		t.Fatal("frozen sync wrote something")
	}

	// A lock entry no longer in the manifest.
	delete(m.Skills, "y")
	delete(m.Skills, "x")
	writeManifest(t, mPath, m)
	_, err = Sync(context.Background(), e.deps, true)
	if err == nil || !strings.Contains(err.Error(), "x") {
		t.Fatalf("err = %v, want frozen error naming x", err)
	}
	if readFile(t, lockPath) != lockBefore {
		t.Fatal("frozen sync changed the lock")
	}

	// Without --frozen the stale entry is dropped and the folder kept.
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	l, _ := lock.Read(lockPath)
	if _, ok := l.Skills["x"]; ok {
		t.Fatal("stale lock entry kept")
	}
	if !exists(filepath.Join(e.project, ".claude", "skills", "x", "SKILL.md")) {
		t.Fatal("sync deleted a folder")
	}
}

func TestSyncNeverOverwritesModified(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	md := filepath.Join(e.project, ".claude", "skills", "x", "SKILL.md")
	write(t, filepath.Dir(md), "SKILL.md", "my edit\n")
	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, md) != "my edit\n" {
		t.Fatal("modified folder overwritten")
	}
	if !hasAction(rep, "kept", "x", "claude", "modified") || out.String() != "kept x (claude): modified\n" {
		t.Fatalf("report = %+v, out = %q", rep, out.String())
	}
}

func TestSyncNeverOverwritesUnmanaged(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	mPath := filepath.Join(e.project, "cali.yaml")
	writeManifest(t, mPath, manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(r) + "//skills/x"},
		"y": {Source: fileURL(r) + "//skills/y"},
	}})
	skills := filepath.Join(e.project, ".claude", "skills")
	write(t, filepath.Join(skills, "x"), "SKILL.md", "mine\n")
	write(t, filepath.Join(skills, "y"), "SKILL.md", skillMD("y")) // identical to upstream

	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(skills, "x", "SKILL.md")) != "mine\n" {
		t.Fatal("unmanaged folder overwritten")
	}
	if !hasAction(rep, "kept", "x", "claude", strings.ReplaceAll(unmanagedWhy, "<skill>", "x")) || !hasAction(rep, "adopted", "y", "claude", "") {
		t.Fatalf("report = %+v", rep)
	}
	if out.String() != "kept x (claude): "+strings.ReplaceAll(unmanagedWhy, "<skill>", "x")+"\nadopted y (claude)\n" {
		t.Fatalf("out = %q", out.String())
	}
	l, _ := lock.Read(filepath.Join(e.project, "cali.lock"))
	if _, ok := l.Skills["x"]; ok {
		t.Fatal("an unmanaged, differing folder must not be locked")
	}
	if _, ok := l.Skills["y"]; !ok {
		t.Fatal("identical folder not adopted into the lock")
	}
}

func TestSyncMissingEntryResolvesRefAndWritesLock(t *testing.T) {
	r := monorepo(t)
	git(t, r, "tag", "v1")
	v1, v1tree := git(t, r, "rev-parse", "HEAD"), git(t, r, "rev-parse", "HEAD:skills/x")
	want := readTree(t, filepath.Join(r, "skills", "x"))
	write(t, r, "skills/x/SKILL.md", skillMD("x")+"newer\n")
	git(t, r, "commit", "-q", "-am", "two")

	e := newEnv(t)
	mPath := filepath.Join(e.project, "cali.yaml")
	writeManifest(t, mPath, manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(r) + "//skills/x", Ref: "v1"},
	}})
	mBefore := readFile(t, mPath)
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	l, err := lock.Read(filepath.Join(e.project, "cali.lock"))
	if err != nil {
		t.Fatal(err)
	}
	ent := l.Skills["x"]
	if ent != (lock.Entry{Source: fileURL(r), Path: "skills/x", Ref: "v1", Commit: v1, Tree: v1tree}) {
		t.Fatalf("lock entry = %+v", ent)
	}
	if !skillfs.Equal(readTree(t, filepath.Join(e.project, ".claude", "skills", "x")), want) {
		t.Fatal("installed folder is not the v1 tree")
	}
	if !hasAction(rep, "installed", "x", "claude", "") {
		t.Fatalf("report = %+v", rep)
	}
	if readFile(t, mPath) != mBefore {
		t.Fatal("manifest rewritten although unchanged")
	}
}

func TestSyncReportsBaseLost(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	// Rewrite history so the locked commit is gone upstream, then lose the local copies.
	git(t, r, "commit", "-q", "--amend", "-m", "rewritten")
	// The mirror is a partial clone that fetches missing objects on demand, so the old commit must really be gone.
	git(t, r, "reflog", "expire", "--expire=now", "--all")
	git(t, r, "gc", "-q", "--prune=now")
	for _, d := range []string{e.deps.Dirs.Data, e.deps.Dirs.Cache, filepath.Join(e.project, ".claude")} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if !hasAction(rep, "base-lost", "x", "", "") || out.String() != "base-lost x\n" {
		t.Fatalf("report = %+v, out = %q", rep, out.String())
	}
}

func TestSyncNothingToDo(t *testing.T) {
	e := newEnv(t)
	rep, err := Sync(context.Background(), e.deps, true)
	if err != nil || len(rep.Actions) != 0 {
		t.Fatalf("rep=%+v err=%v", rep, err)
	}
	if exists(filepath.Join(e.project, "cali.lock")) || exists(filepath.Join(e.project, "cali.yaml")) {
		t.Fatal("sync with nothing to do wrote files")
	}
}

func editLock(t *testing.T, p string, f func(*lock.Entry)) {
	t.Helper()
	l, err := lock.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	e := l.Skills["x"]
	f(&e)
	l.Skills["x"] = e
	if err := lock.Write(p, l); err != nil {
		t.Fatal(err)
	}
}

// Intent (CALI-19 machine 2): sync, update and status say the same about a source
// change in cali.yaml. The lock is never trusted for the new source and never
// dropped; the way out is named.
const unmanagedWhy = "unmanaged: a folder is there that differs from upstream; move it aside, or run cali remove --force <skill>, then cali add"

func TestSyncIgnoresLockEntryFromAnotherSource(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	lockPath := filepath.Join(e.project, "cali.lock")
	// A committed lock pointing elsewhere; the fixture URL does not exist, so fetching it would fail.
	editLock(t, lockPath, func(en *lock.Entry) { en.Source = fileURL(filepath.Join(t.TempDir(), "elsewhere")) })
	for _, d := range []string{e.deps.Dirs.Data, e.deps.Dirs.Cache} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	before := readFile(t, lockPath)
	var out bytes.Buffer
	e.deps.Stdout = &out
	_, err := Sync(context.Background(), e.deps, false) // no fetch: the data and cache folders are gone
	if !errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want ErrSkipped", err)
	}
	if want := "x: skipped: cali.yaml names another source or path than cali.lock; run cali remove x, then cali add\n"; out.String() != want {
		t.Fatalf("out = %q, want %q", out.String(), want)
	}
	if readFile(t, lockPath) != before {
		t.Fatal("sync changed or dropped the lock entry")
	}
}

func TestSyncFrozenFailsOnLockDrift(t *testing.T) {
	cases := map[string]func(*lock.Entry){
		"source": func(en *lock.Entry) { en.Source = "file:///nonexistent/elsewhere" },
		"path":   func(en *lock.Entry) { en.Path = "skills/y" },
		"ref":    func(en *lock.Entry) { en.Ref = "v9" },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			r := monorepo(t)
			e := newEnv(t)
			addX(t, e, r)
			lockPath := filepath.Join(e.project, "cali.lock")
			editLock(t, lockPath, f)
			before := readFile(t, lockPath)
			_, err := Sync(context.Background(), e.deps, true)
			if err == nil || !strings.Contains(err.Error(), "--frozen") || !strings.Contains(err.Error(), ": x") {
				t.Fatalf("err = %v, want frozen error naming x", err)
			}
			if readFile(t, lockPath) != before {
				t.Fatal("frozen sync changed the lock")
			}
		})
	}
}

func TestSyncUnmanagedTargetBlocksOtherTargets(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude", "copilot"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(r) + "//skills/x"},
		"y": {Source: fileURL(r) + "//skills/y"},
	}})
	write(t, filepath.Join(e.project, ".claude", "skills", "x"), "SKILL.md", "mine\n")
	write(t, filepath.Join(e.project, ".claude", "skills", "y"), "SKILL.md", "mine\n")
	write(t, filepath.Join(e.project, ".github", "skills", "y"), "SKILL.md", skillMD("y")) // identical
	var out bytes.Buffer
	e.deps.Stdout = &out
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	if out.String() != "kept x (claude): "+strings.ReplaceAll(unmanagedWhy, "<skill>", "x")+"\nkept y (claude): "+strings.ReplaceAll(unmanagedWhy, "<skill>", "y")+"\n" {
		t.Fatalf("out = %q", out.String())
	}
	if exists(filepath.Join(e.project, ".github", "skills", "x")) {
		t.Fatal("installed into another target of a skill with an unmanaged target")
	}
}

func TestSyncRefusesLockWithoutManifest(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	manifestPath := filepath.Join(e.project, "cali.yaml")
	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(e.project, "cali.lock")
	before := readFile(t, lockPath)
	_, err := Sync(context.Background(), e.deps, false)
	if err == nil || !strings.Contains(err.Error(), manifestPath) {
		t.Fatalf("err = %v, want an error naming %s", err, manifestPath)
	}
	if got := readFile(t, lockPath); got != before {
		t.Fatalf("lock changed:\n%s", got)
	}
}

func TestSyncKeepsLockWhenOnlyRefChanged(t *testing.T) {
	r := monorepo(t)
	git(t, r, "tag", "v1")
	write(t, r, "skills/x/SKILL.md", skillMD("x")+"newer\n")
	git(t, r, "commit", "-q", "-am", "two")
	git(t, r, "tag", "v2")

	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x@v1", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	mPath, lockPath := filepath.Join(e.project, "cali.yaml"), filepath.Join(e.project, "cali.lock")
	folder := filepath.Join(e.project, ".claude", "skills", "x")
	m := readManifest(t, mPath)
	s := m.Skills["x"]
	s.Ref = "v2"
	m.Skills["x"] = s
	writeManifest(t, mPath, m)
	lockBefore, folderBefore := readFile(t, lockPath), readTree(t, folder)

	if _, err := Sync(context.Background(), e.deps, true); err == nil || !strings.Contains(err.Error(), "x") || !strings.Contains(err.Error(), "cali update") {
		t.Fatalf("frozen err = %v, want error naming x and cali update", err)
	}
	var out bytes.Buffer
	e.deps.Stdout = &out
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	if out.String() != "ref changed x: cali.yaml names another ref than cali.lock; run cali update --apply\n" {
		t.Fatalf("out = %q", out.String())
	}
	if readFile(t, lockPath) != lockBefore {
		t.Fatal("sync changed the lock entry")
	}
	if !skillfs.Equal(readTree(t, folder), folderBefore) {
		t.Fatal("sync touched the folder")
	}
}

func TestSyncSkipsSkillWithBadUpstreamContent(t *testing.T) {
	cases := map[string]func(t *testing.T, r string){
		"frontmatter": func(t *testing.T, r string) {
			write(t, r, "skills/x/SKILL.md", "---\nname: [x]\ndescription: d\n---\n")
		},
		"symlink": func(t *testing.T, r string) {
			if err := os.Symlink("SKILL.md", filepath.Join(r, "skills", "x", "link.md")); err != nil {
				t.Skip("no symlinks here:", err)
			}
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			r := monorepo(t)
			spoil(t, r)
			git(t, r, "add", ".")
			git(t, r, "commit", "-q", "-m", "spoil x")
			e := newEnv(t)
			writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
				"x": {Source: fileURL(r) + "//skills/x"},
				"y": {Source: fileURL(r) + "//skills/y"},
			}})
			var out bytes.Buffer
			e.deps.Stdout = &out
			rep, err := Sync(context.Background(), e.deps, false)
			if !errors.Is(err, ErrSkipped) {
				t.Fatalf("err = %v, want ErrSkipped", err)
			}
			if !hasAction(rep, "installed", "y", "claude", "") || !strings.Contains(out.String(), "x: skipped: ") {
				t.Fatalf("report = %+v, out = %q", rep, out.String())
			}
			if exists(filepath.Join(e.project, ".claude", "skills", "x")) {
				t.Fatal("x was installed")
			}
			l, err := lock.Read(filepath.Join(e.project, "cali.lock"))
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := l.Skills["x"]; ok || l.Skills["y"].Tree == "" {
				t.Fatalf("lock = %+v", l)
			}
		})
	}
}

func TestSyncSkipLeavesLockAndFoldersOfThatSkill(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/y", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	// Point x's lock entry at an upstream commit whose folder no longer validates.
	write(t, r, "skills/x/SKILL.md", "---\nname: x\ndescription: d\nmetadata:\n  cali-requires: [y]\n---\n")
	git(t, r, "commit", "-q", "-am", "spoil x")
	lockPath := filepath.Join(e.project, "cali.lock")
	editLock(t, lockPath, func(en *lock.Entry) {
		en.Commit, en.Tree = git(t, r, "rev-parse", "HEAD"), git(t, r, "rev-parse", "HEAD:skills/x")
	})
	lockBefore := readFile(t, lockPath)
	xDir := filepath.Join(e.project, ".claude", "skills", "x")
	write(t, xDir, "local.md", "mine\n")
	xBefore := readTree(t, xDir)
	for _, d := range []string{e.deps.Dirs.Data, filepath.Join(e.project, ".claude", "skills", "y")} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, frozen := range []bool{true, false} {
		rep, err := Sync(context.Background(), e.deps, frozen)
		if !errors.Is(err, ErrSkipped) {
			t.Fatalf("frozen=%v: err = %v, want ErrSkipped", frozen, err)
		}
		if !hasAction(rep, "skipped", "x", "", rep.Actions[0].Detail) || rep.Actions[0].String() != "x: skipped: "+rep.Actions[0].Detail {
			t.Fatalf("frozen=%v: report = %+v", frozen, rep)
		}
		if readFile(t, lockPath) != lockBefore || !skillfs.Equal(readTree(t, xDir), xBefore) {
			t.Fatalf("frozen=%v: x's lock entry or folder changed", frozen)
		}
		if !exists(filepath.Join(e.project, ".claude", "skills", "y", "SKILL.md")) {
			t.Fatalf("frozen=%v: y not installed", frozen)
		}
	}
}

func TestSyncFetchFailureStaysFatal(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(filepath.Join(t.TempDir(), "gone")) + "//skills/x"},
		"y": {Source: fileURL(r) + "//skills/y"},
	}})
	_, err := Sync(context.Background(), e.deps, false)
	if err == nil || errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want a fatal fetch error", err)
	}
	if exists(filepath.Join(e.project, ".claude", "skills", "y")) {
		t.Fatal("y installed although sync failed")
	}
}

func TestSyncSkipsUnlockedSkillGoneUpstream(t *testing.T) {
	cases := map[string]manifest.Skill{
		"ref":    {Ref: "gone"},
		"folder": {},
	}
	for name, x := range cases {
		t.Run(name, func(t *testing.T) {
			r := monorepo(t)
			e := newEnv(t)
			x.Source = fileURL(r) + "//skills/x"
			if name == "folder" {
				x.Source = fileURL(r) + "//skills/gone"
			}
			writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
				"x": x,
				"y": {Source: fileURL(r) + "//skills/y"},
			}})
			var out bytes.Buffer
			e.deps.Stdout = &out
			rep, err := Sync(context.Background(), e.deps, false)
			if !errors.Is(err, ErrSkipped) {
				t.Fatalf("err = %v, want ErrSkipped", err)
			}
			if !hasAction(rep, "installed", "y", "claude", "") || !strings.Contains(out.String(), "x: skipped: ") || !strings.Contains(out.String(), "not found upstream") {
				t.Fatalf("report = %+v, out = %q", rep, out.String())
			}
			l, err := lock.Read(filepath.Join(e.project, "cali.lock"))
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := l.Skills["x"]; ok || l.Skills["y"].Tree == "" {
				t.Fatalf("lock = %+v", l)
			}
		})
	}
}

// SCR-14 piece 2: sync --prune removes installed skills dropped from cali.yaml.
func TestSyncPrune(t *testing.T) {
	setup := func(t *testing.T) (env, string, string) {
		r := monorepo(t)
		e := newEnv(t)
		addX(t, e, r)
		mPath := filepath.Join(e.project, "cali.yaml")
		m := readManifest(t, mPath)
		delete(m.Skills, "x")
		writeManifest(t, mPath, m)
		return e, filepath.Join(e.project, ".claude", "skills", "x"), filepath.Join(e.project, "cali.lock")
	}
	ctx := context.Background()

	t.Run("off by default keeps the folder", func(t *testing.T) {
		e, folder, _ := setup(t)
		if _, err := Sync(ctx, e.deps, false); err != nil || !exists(folder) {
			t.Fatalf("err=%v, folder exists=%v", err, exists(folder))
		}
	})
	t.Run("removes an unmodified folder after a backup", func(t *testing.T) {
		e, folder, lockPath := setup(t)
		e.deps.Prune = true
		rep, err := Sync(ctx, e.deps, false)
		if err != nil {
			t.Fatal(err)
		}
		if exists(folder) {
			t.Fatal("folder not pruned")
		}
		found := false
		for _, a := range rep.Actions {
			found = found || (a.Kind == "pruned" && a.Name == "x" && a.Target == "claude")
		}
		if !found {
			t.Fatalf("no pruned action: %v", rep.Actions)
		}
		if l, _ := lock.Read(lockPath); len(l.Skills) != 0 {
			t.Fatal("lock entry kept")
		}
		if ents, _ := os.ReadDir(filepath.Join(e.deps.Dirs.Data, "backups")); len(ents) == 0 {
			t.Fatal("no backup written")
		}
	})
	t.Run("keeps a modified folder", func(t *testing.T) {
		e, folder, _ := setup(t)
		md := filepath.Join(folder, "SKILL.md")
		if err := os.WriteFile(md, []byte(readFile(t, md)+"mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		e.deps.Prune = true
		rep, err := Sync(ctx, e.deps, false)
		if err != nil {
			t.Fatal(err)
		}
		if !exists(md) || !hasAction(rep, "kept", "x", "claude", "modified") {
			t.Fatalf("modified folder not kept: %v", rep.Actions)
		}
	})
}

// Task brief: --prune must respect --target.
func TestSyncPruneRespectsTarget(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude", "copilot"}}); err != nil {
		t.Fatal(err)
	}
	mPath := filepath.Join(e.project, "cali.yaml")
	m := readManifest(t, mPath)
	delete(m.Skills, "x")
	writeManifest(t, mPath, m)
	e.deps.Prune, e.deps.Targets = true, []string{"copilot"}
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(e.project, ".github", "skills", "x")) {
		t.Fatal("copilot folder not pruned")
	}
	if !exists(filepath.Join(e.project, ".claude", "skills", "x")) {
		t.Fatal("prune touched the claude target despite --target copilot")
	}
}

// Issue #62: sync pins and stores an on-demand skill but copies nothing into
// the skills folders; cali load does that later.
func TestSyncOnDemandPinsAndStoresWithoutInstalling(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(r) + "//skills/x", Load: manifest.LoadOnDemand},
	}})
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Actions) != 0 {
		t.Fatalf("actions = %+v, want none", rep.Actions)
	}
	if _, err := os.Lstat(filepath.Join(e.project, ".claude", "skills", "x")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an on-demand skill was installed: %v", err)
	}
	l, err := lock.Read(filepath.Join(e.project, "cali.lock"))
	if err != nil || l.Skills["x"].Tree == "" {
		t.Fatalf("lock entry missing: %+v, %v", l.Skills["x"], err)
	}
	if _, ok, err := store.Get(e.deps.Dirs.Data, l.Skills["x"].Tree); err != nil || !ok {
		t.Fatalf("pristine copy not stored: ok=%v err=%v", ok, err)
	}
	// Frozen sync accepts the resulting lock.
	if _, err := Sync(context.Background(), e.deps, true); err != nil {
		t.Fatalf("frozen sync: %v", err)
	}
}

// moveLockTo makes cali.lock pin the current upstream version of skill x, as
// another home or machine would have, with its stored copy.
func moveLockTo(t *testing.T, e env, r string) {
	t.Helper()
	write(t, r, "skills/x/SKILL.md", skillMD("x")+"upstream two\n")
	git(t, r, "add", ".")
	git(t, r, "commit", "-q", "-m", "two")
	tree := git(t, r, "rev-parse", "HEAD:skills/x")
	commit := git(t, r, "rev-parse", "HEAD")
	if err := store.Put(e.deps.Dirs.Data, tree, skillfs.Tree{
		{Path: "SKILL.md", Data: []byte(skillMD("x") + "upstream two\n")},
		{Path: "scripts/run.sh", Data: []byte("echo x\n")},
	}); err != nil {
		t.Fatal(err)
	}
	editLock(t, filepath.Join(e.project, "cali.lock"), func(en *lock.Entry) { en.Tree, en.Commit = tree, commit })
}

// CALI-19 machine 1: the lock is ahead, the folder is old and unedited.
// Sync brings it to the lock after a backup instead of keeping it as modified.
func TestSyncBringsBehindFolderForward(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	moveLockTo(t, e, r)
	md := filepath.Join(e.project, ".claude", "skills", "x", "SKILL.md")
	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Sync(context.Background(), e.deps, false)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := readFile(t, md); got != skillMD("x")+"upstream two\n" {
		t.Fatalf("folder not brought forward: %q", got)
	}
	if !strings.HasPrefix(out.String(), "updated x (claude): behind, no edits; backup ") {
		t.Fatalf("out = %q (report %+v)", out.String(), rep)
	}
	if ents, _ := os.ReadDir(filepath.Join(e.deps.Dirs.Data, "backups")); len(ents) == 0 {
		t.Fatal("no backup was taken")
	}
	// A second sync has nothing to do.
	out.Reset()
	if _, err := Sync(context.Background(), e.deps, false); err != nil || out.Len() != 0 {
		t.Fatalf("second sync: %v %q", err, out.String())
	}
}

// An edit on an old folder is still never overwritten.
func TestSyncKeepsEditedBehindFolder(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	moveLockTo(t, e, r)
	md := filepath.Join(e.project, ".claude", "skills", "x", "SKILL.md")
	write(t, filepath.Dir(md), "SKILL.md", "my edit\n")
	var out bytes.Buffer
	e.deps.Stdout = &out
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	if readFile(t, md) != "my edit\n" || out.String() != "kept x (claude): modified\n" {
		t.Fatalf("folder %q, out %q", readFile(t, md), out.String())
	}
}
