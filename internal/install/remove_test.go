package install

import (
	"bytes"
	"context"
	"github.com/rojcarranza/cali/internal/swap"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/skillfs"
)

func backups(t *testing.T, e env, name string) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(e.deps.Dirs.Data, "backups", name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range ents {
		out = append(out, filepath.Join(e.deps.Dirs.Data, "backups", name, d.Name()))
	}
	return out
}

func TestRemoveBacksUpAndDropsEntries(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	for _, s := range []string{"x", "y"} {
		if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/" + s}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Remove(context.Background(), e.deps, "nope", false); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("err = %v, want not-in-manifest error", err)
	}
	want := readTree(t, filepath.Join(r, "skills", "x"))

	var out bytes.Buffer
	e.deps.Stdout = &out
	if err := Remove(context.Background(), e.deps, "x", false); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude/skills/x", ".github/skills/x"} {
		if exists(filepath.Join(e.project, filepath.FromSlash(d))) {
			t.Errorf("%s not removed", d)
		}
	}
	if !exists(filepath.Join(e.project, ".claude", "skills", "y", "SKILL.md")) {
		t.Fatal("other skill touched")
	}
	bs := backups(t, e, "x")
	if len(bs) != 2 {
		t.Fatalf("backups = %v, want one per target", bs)
	}
	for _, b := range bs {
		if !skillfs.Equal(readTree(t, filepath.Join(b, "files")), want) {
			t.Errorf("backup %s differs from the removed folder", b)
		}
		if !strings.Contains(out.String(), b) {
			t.Errorf("output %q does not name backup %s", out.String(), b)
		}
	}
	m := readManifest(t, filepath.Join(e.project, "cali.yaml"))
	l, _ := lock.Read(filepath.Join(e.project, "cali.lock"))
	if _, ok := m.Skills["x"]; ok {
		t.Fatal("manifest entry kept")
	}
	if _, ok := l.Skills["x"]; ok {
		t.Fatal("lock entry kept")
	}
	if _, ok := m.Skills["y"]; !ok {
		t.Fatal("other manifest entry dropped")
	}
	if _, ok := l.Skills["y"]; !ok {
		t.Fatal("other lock entry dropped")
	}
}

func TestRemoveBlocksOnLocalEditsWithoutForce(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x"}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(e.project, ".claude", "skills", "x")
	copilot := filepath.Join(e.project, ".github", "skills", "x")
	write(t, copilot, "SKILL.md", "my edit\n")

	err := Remove(context.Background(), e.deps, "x", false)
	if err == nil || !strings.Contains(err.Error(), copilot) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, want local-edits error naming %s", err, copilot)
	}
	if !exists(claude) || !exists(copilot) || backups(t, e, "x") != nil {
		t.Fatal("something changed before the refusal")
	}
	if _, ok := readManifest(t, filepath.Join(e.project, "cali.yaml")).Skills["x"]; !ok {
		t.Fatal("manifest entry dropped on refusal")
	}

	if err := Remove(context.Background(), e.deps, "x", true); err != nil {
		t.Fatal(err)
	}
	if exists(claude) || exists(copilot) {
		t.Fatal("--force did not remove the folders")
	}
	edited := false
	for _, b := range backups(t, e, "x") {
		if bb, err := os.ReadFile(filepath.Join(b, "files", "SKILL.md")); err == nil && string(bb) == "my edit\n" {
			edited = true
		}
	}
	if !edited {
		t.Fatal("the local edit is not in a backup")
	}
}

func TestRemoveKeepsPristineWhileReferenced(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	for _, g := range []bool{false, true} {
		if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Global: g}); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := lock.Read(filepath.Join(e.project, "cali.lock"))
	pristine := filepath.Join(e.deps.Dirs.Data, "pristine", l.Skills["x"].Tree)
	if err := Remove(context.Background(), e.deps, "x", false); err != nil {
		t.Fatal(err)
	}
	if !exists(pristine) {
		t.Fatal("pristine copy deleted while the global lock still references it")
	}
	if !exists(filepath.Join(e.deps.Dirs.Home, ".claude", "skills", "x", "SKILL.md")) {
		t.Fatal("global install touched by a project remove")
	}
}

func TestRemoveRefusesSymlinkedFolder(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.project, ".claude", "skills", "x")
	elsewhere := t.TempDir()
	if err := os.Rename(final, filepath.Join(elsewhere, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "x"), final); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := Remove(context.Background(), e.deps, "x", true); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("err = %v, want symlink refusal", err)
	}
	if !exists(filepath.Join(elsewhere, "x", "SKILL.md")) {
		t.Fatal("symlink target touched")
	}
}

func TestRemoveAbortsWhenFolderChangesDuringBackup(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.project, ".claude", "skills", "x")
	asideHook(t, func(dir string) { write(t, dir, "SKILL.md", "late edit\n") })

	err := Remove(context.Background(), e.deps, "x", false)
	if err == nil || !strings.Contains(err.Error(), final) {
		t.Fatalf("err = %v, want abort naming %s", err, final)
	}
	if b, _ := os.ReadFile(filepath.Join(final, "SKILL.md")); string(b) != "late edit\n" {
		t.Fatal("folder removed or changed after a concurrent edit")
	}
	if _, ok := readManifest(t, filepath.Join(e.project, "cali.yaml")).Skills["x"]; !ok {
		t.Fatal("manifest entry dropped")
	}
	if l, _ := lock.Read(filepath.Join(e.project, "cali.lock")); l.Skills["x"].Tree == "" {
		t.Fatal("lock entry dropped")
	}
}

func TestRemoveLeavesEveryTargetWhenOneChangesDuringBackup(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude", "copilot"}}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(e.project, ".claude", "skills", "x")
	copilot := filepath.Join(e.project, ".github", "skills", "x")
	asideHook(t, func(dir string) {
		if dir == copilot {
			write(t, dir, "SKILL.md", "late edit\n")
		}
	})

	if err := Remove(context.Background(), e.deps, "x", false); err == nil || !strings.Contains(err.Error(), copilot) {
		t.Fatalf("err = %v, want abort naming %s", err, copilot)
	}
	if _, err := os.Stat(filepath.Join(claude, "SKILL.md")); err != nil {
		t.Fatalf("claude folder removed although the remove stopped: %v", err)
	}
	if got := readFile(t, filepath.Join(copilot, "SKILL.md")); got != "late edit\n" {
		t.Fatalf("copilot SKILL.md = %q", got)
	}
	for _, dir := range []string{filepath.Dir(claude), filepath.Dir(copilot)} {
		ents, _ := os.ReadDir(dir)
		for _, en := range ents {
			if strings.HasPrefix(en.Name(), ".cali-") {
				t.Errorf("leftover %s in %s", en.Name(), dir)
			}
		}
	}
}

func TestRemoveDoesNotMoveBackFoldersAlreadyDeleted(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a read-only directory to stop the delete")
	}
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude", "copilot"}}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(e.project, ".claude", "skills", "x")
	copilot := filepath.Join(e.project, ".github", "skills", "x")
	asideHook(t, func(dir string) {
		if dir == copilot { // the second delete fails: its files cannot be removed
			if err := os.Chmod(dir, 0o555); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Cleanup(func() {
		swap.Hook = nil
		parent := filepath.Dir(copilot)
		ents, _ := os.ReadDir(parent)
		for _, en := range ents {
			_ = os.Chmod(filepath.Join(parent, en.Name()), 0o755)
		}
	})

	err := Remove(context.Background(), e.deps, "x", false)
	if err == nil || !strings.Contains(err.Error(), "remove "+copilot) {
		t.Fatalf("err = %v, want delete failure naming %s", err, copilot)
	}
	if strings.Contains(err.Error(), "could not move") {
		t.Fatalf("tried to move back a folder already deleted: %v", err)
	}
	if exists(claude) {
		t.Fatal("claude folder came back after it was deleted")
	}
}

func TestRemoveAbortsOnLineEndingOnlyChangeDuringBackup(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.project, ".claude", "skills", "x")
	crlf := strings.ReplaceAll(readFile(t, filepath.Join(final, "SKILL.md")), "\n", "\r\n")
	asideHook(t, func(dir string) { write(t, dir, "SKILL.md", crlf) })

	if err := Remove(context.Background(), e.deps, "x", false); err == nil || !strings.Contains(err.Error(), final) {
		t.Fatalf("err = %v, want abort naming %s", err, final)
	}
	if got := readFile(t, filepath.Join(final, "SKILL.md")); got != crlf {
		t.Fatal("folder removed after a line-ending-only edit")
	}
}

func TestRemoveForceBacksUpFolderBreakingUpstreamRules(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(e.project, ".claude", "skills", "x")
	if err := os.Remove(filepath.Join(claude, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	write(t, claude, ".git/HEAD", "ref: refs/heads/main\n")
	write(t, claude, "aux.md", "notes\n")
	want := readTree(t, claude)

	if err := Remove(context.Background(), e.deps, "x", true); err != nil {
		t.Fatal(err)
	}
	if exists(claude) {
		t.Fatal("folder not removed")
	}
	bs := backups(t, e, "x")
	if len(bs) != 1 || !skillfs.SameBytes(readTree(t, filepath.Join(bs[0], "files")), want) {
		t.Fatalf("backups = %v, want one holding the removed folder", bs)
	}
}

func TestRemoveFinishesWhenTheVersionRecordCannotBeWritten(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x"}); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(e.deps.Dirs.Data, "bases.json")
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(rec, 0o755); err != nil { // reading or replacing the record now fails
		t.Fatal(err)
	}
	var warn bytes.Buffer
	e.deps.Warn = &warn
	if err := Remove(context.Background(), e.deps, "x", false); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude/skills", ".github/skills"} {
		ents, _ := os.ReadDir(filepath.Join(e.project, filepath.FromSlash(d)))
		if len(ents) != 0 {
			t.Errorf("%s still holds %v", d, ents)
		}
	}
	if _, ok := readManifest(t, filepath.Join(e.project, "cali.yaml")).Skills["x"]; ok {
		t.Fatal("manifest entry kept")
	}
	if !strings.Contains(warn.String(), "warning: could not forget the version of") {
		t.Fatalf("warnings = %q, want one about the record", warn.String())
	}
}

// asideHook runs f with the folder about to be moved aside, which is just
// after the remove backed it up.
func asideHook(t *testing.T, f func(dir string)) {
	t.Helper()
	swap.Hook = func(step swap.Step, s *swap.Swap) error {
		if step == swap.StepAside {
			f(s.Final)
		}
		return nil
	}
	t.Cleanup(func() { swap.Hook = nil })
}

// A folder that changes after it moved aside, while the next one is moved,
// stops the remove before any is deleted.
func TestRemoveChecksEveryFolderBeforeDeletingAny(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	if _, err := Add(context.Background(), e.deps, AddRequest{Spec: fileURL(r) + "//skills/x", Targets: []string{"claude", "copilot"}}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(e.project, ".claude", "skills", "x")
	copilot := filepath.Join(e.project, ".github", "skills", "x")
	swap.Hook = func(step swap.Step, s *swap.Swap) error {
		if step == swap.StepAside && s.Final == copilot { // the claude folder is already aside
			ents, _ := os.ReadDir(filepath.Dir(claude))
			for _, en := range ents {
				if strings.HasPrefix(en.Name(), ".cali-old-") {
					write(t, filepath.Join(filepath.Dir(claude), en.Name()), "late.md", "late\n")
				}
			}
		}
		return nil
	}
	t.Cleanup(func() { swap.Hook = nil })

	if err := Remove(context.Background(), e.deps, "x", false); err == nil || !strings.Contains(err.Error(), claude) {
		t.Fatalf("err = %v, want abort naming %s", err, claude)
	}
	for _, dir := range []string{claude, copilot} {
		if !exists(filepath.Join(dir, "SKILL.md")) {
			t.Errorf("%s was deleted although the remove stopped", dir)
		}
	}
	if got := readFile(t, filepath.Join(claude, "late.md")); got != "late\n" {
		t.Fatalf("late edit lost: %q", got)
	}
}
