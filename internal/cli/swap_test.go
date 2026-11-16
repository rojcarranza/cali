package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/swap"
)

// CALI-19 machine 3: a run that stopped between the folder swap and the lock
// write is listed by doctor (it was listed by nothing) and finished by the
// next update (it left the .cali-old-* folder for good).
func TestStoppedUpdateIsListedByDoctorAndFinishedByUpdate(t *testing.T) {
	repoURL, project := addX(t)
	r := strings.TrimPrefix(repoURL, "file://")
	if err := os.WriteFile(filepath.Join(r, "skills", "x", "more.md"), []byte("more\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, r, "add", ".")
	gitRun(t, r, "commit", "-q", "-m", "two")

	swap.Hook = func(step swap.Step, _ *swap.Swap) error {
		if step == swap.StepCommit {
			return swap.ErrCrash
		}
		return nil
	}
	t.Cleanup(func() { swap.Hook = nil })
	if code, _, _ := run("update", "--apply"); code == 0 {
		t.Fatal("the stopped update reported success")
	}
	swap.Hook = nil

	code, out, _ := run("doctor", "--exit-code")
	if code != 1 || !strings.Contains(out, "interrupted x:") || !strings.Contains(out, "stopped after placing the new folder") {
		t.Fatalf("doctor after the stop: %d\n%s", code, out)
	}

	if code, out, errs := run("update", "--apply"); code != 0 {
		t.Fatalf("update after the stop: %d %q %q", code, out, errs)
	}
	if code, out, _ := run("doctor", "--exit-code"); code != 0 || strings.Contains(out, "interrupted") {
		t.Fatalf("doctor after the next update: %d\n%s", code, out)
	}
	ents, _ := os.ReadDir(filepath.Join(project, ".claude", "skills"))
	for _, e := range ents {
		if swap.Leftover(e.Name()) {
			t.Fatalf("leftover %s after the next update", e.Name())
		}
	}
	if b, err := os.ReadFile(filepath.Join(project, ".claude", "skills", "x", "more.md")); err != nil || string(b) != "more\n" {
		t.Fatalf("more.md = %q, %v", b, err)
	}
}

// A leftover folder with no record has no skill name. doctor prints its line
// without an empty name in front of the colon.
func TestDoctorLineForALeftoverWithoutARecordHasNoEmptyName(t *testing.T) {
	_, project := addX(t)
	bare := filepath.Join(project, ".claude", "skills", ".cali-old-333")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("doctor", "--exit-code")
	if code != 1 || !strings.Contains(out, bare+": left by an earlier run") {
		t.Fatalf("doctor: %d\n%s", code, out)
	}
	if strings.Contains(out, "interrupted :") {
		t.Fatalf("doctor line has an empty skill name:\n%s", out)
	}
}
