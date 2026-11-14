package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/lock"
)

// CALI-19 machine 2: every command reads one state table, so no state leaves
// two commands pointing at each other. Each test below is one of the four
// loops the audit reproduced; each ends with the command the table names
// actually leaving the state.

func addX(t *testing.T) (repoURL, project string) {
	t.Helper()
	repoURL, project = setup(t)
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	return repoURL, project
}

func editManifest(t *testing.T, project, from, to string) {
	t.Helper()
	mp := filepath.Join(project, "cali.yaml")
	b, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), from) {
		t.Fatalf("manifest has no %q:\n%s", from, b)
	}
	if err := os.WriteFile(mp, []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRefOnlyChangeIsOneStateInEveryCommand(t *testing.T) {
	repoURL, project := addX(t)
	gitRun(t, strings.TrimPrefix(repoURL, "file://"), "tag", "v1")
	editManifest(t, project, "    source:", "    ref: v1\n    source:")

	code, out, _ := run("status", "--offline", "--exit-code")
	if code != 1 || !strings.Contains(out, "ref-changed") || !strings.Contains(out, "cali update --apply") {
		t.Fatalf("status: %d %q (it used to say ok)", code, out)
	}
	code, out, _ = run("sync")
	if code != 0 || !strings.Contains(out, "ref changed x: cali.yaml names another ref than cali.lock; run cali update --apply") {
		t.Fatalf("sync: %d %q", code, out)
	}
	if code, _, _ := run("sync", "--frozen"); code != 1 {
		t.Fatalf("sync --frozen exit = %d, want 1", code)
	}
	t.Setenv("CALI_AGENT", "1")
	if _, out, _ := run("status", "--offline"); !strings.HasSuffix(out, "next: cali update --apply\n") {
		t.Fatalf("agent hint: %q", out)
	}
	t.Setenv("CALI_AGENT", "")
	if code, _, errs := run("update", "--apply"); code != 0 {
		t.Fatalf("update --apply: %d %q", code, errs)
	}
	if code, out, _ := run("status", "--offline", "--exit-code"); code != 0 {
		t.Fatalf("status after the way out: %d %q", code, out)
	}
}

func TestSourceChangeIsKeptAndNamesTheWayOut(t *testing.T) {
	repoURL, project := addX(t)
	r := strings.TrimPrefix(repoURL, "file://")
	if err := os.MkdirAll(filepath.Join(r, "alt", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r, "alt", "x", "SKILL.md"), []byte("---\nname: x\ndescription: X.\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, r, "add", ".")
	gitRun(t, r, "commit", "-q", "-m", "two")
	editManifest(t, project, "//skills/x", "//alt/x")
	lockBefore, _ := os.ReadFile(filepath.Join(project, "cali.lock"))

	code, out, _ := run("sync")
	if code != 1 || !strings.Contains(out, "run cali remove x, then cali add") {
		t.Fatalf("sync: %d %q (it used to drop the entry and exit 0)", code, out)
	}
	if after, _ := os.ReadFile(filepath.Join(project, "cali.lock")); string(after) != string(lockBefore) {
		t.Fatal("sync changed the lock entry")
	}
	if code, out, _ := run("status", "--offline"); code != 0 || !strings.Contains(out, "source-changed") {
		t.Fatalf("status: %d %q", code, out)
	}
	if code, out, errs := run("update"); code != 1 || !strings.Contains(out+errs, "run cali remove x, then cali add") {
		t.Fatalf("update: %d %q %q", code, out, errs)
	}
	if code, _, errs := run("load", "x"); code != 1 || !strings.Contains(errs, "run cali remove x, then cali add") {
		t.Fatalf("load: %d %q", code, errs)
	}
	// The named way out works without --force.
	if code, _, errs := run("remove", "x"); code != 0 {
		t.Fatalf("remove: %d %q", code, errs)
	}
	if code, _, errs := run("add", repoURL+"//alt/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	if code, out, _ := run("status", "--offline", "--exit-code"); code != 0 {
		t.Fatalf("status after the way out: %d %q", code, out)
	}
}

func TestFolderBeforeTheEntryNamesTheWayOut(t *testing.T) {
	repoURL, project := addX(t)
	dir := filepath.Join(project, ".claude", "skills", "x")
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(project, "cali.lock")); err != nil { // the folder is there, the entry is not
		t.Fatal(err)
	}
	code, out, _ := run("sync")
	if !strings.Contains(out, "cali remove --force x, then cali add") {
		t.Fatalf("sync: %d %q", code, out)
	}
	if l, _ := lock.Read(filepath.Join(project, "cali.lock")); len(l.Skills) != 0 {
		t.Fatalf("lock = %+v", l)
	}
	// add --adopt and remove both used to refuse; remove --force is the named way out and keeps a backup.
	if code, _, errs := run("remove", "x"); code != 1 || !strings.Contains(errs, "--force") {
		t.Fatalf("remove without --force: %d %q", code, errs)
	}
	if code, _, errs := run("remove", "--force", "x"); code != 0 {
		t.Fatalf("remove --force: %d %q", code, errs)
	}
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
}

func TestCatalogAndLoadAgreeOnAModifiedFolder(t *testing.T) {
	_, project := addX(t)
	if err := os.WriteFile(filepath.Join(project, ".claude", "skills", "x", "SKILL.md"), []byte("---\nname: x\ndescription: X.\n---\nmine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run("catalog", "--json")
	if !strings.Contains(out, `"state": "modified"`) || !strings.Contains(out, `"loaded": true`) {
		t.Fatalf("catalog: %q", out)
	}
	code, out, _ := run("load", "x")
	if code != 1 || !strings.Contains(out, "kept x (claude): modified") {
		t.Fatalf("load: %d %q", code, out)
	}
	if _, out, _ := run("status", "--offline"); !strings.Contains(out, "modified") {
		t.Fatalf("status: %q", out)
	}
}

// A symlink where the folder should be is modified in every command, never base-lost.
func TestSymlinkFolderIsModifiedEverywhere(t *testing.T) {
	_, project := addX(t)
	dir := filepath.Join(project, ".claude", "skills", "x")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), dir); err != nil {
		t.Skip("no symlinks here")
	}
	if _, out, _ := run("catalog", "--json"); !strings.Contains(out, `"state": "modified"`) {
		t.Fatalf("catalog: %q", out)
	}
	if code, out, _ := run("load", "x"); code != 1 || !strings.Contains(out, "kept x (claude): modified") {
		t.Fatalf("load: %d %q", code, out)
	}
}
