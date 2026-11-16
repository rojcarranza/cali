package update

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/swap"
)

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Dir(dir))
	var out []string
	for _, e := range ents {
		if swap.Leftover(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// CALI-19 machine 3, fault 1: an update stopped between the folder swap and
// the lock write left a .cali-old-* folder for good. The next run now finishes
// the swap, keeps the old folder in a backup and moves the lock.
func TestStoppedUpdateIsFinishedByTheNextRun(t *testing.T) {
	f := setup(t, "x", map[string]string{"SKILL.md": skillMD("x", "")})
	f.upstream(t, map[string]string{"more.md": "more\n"})
	before := f.lock(t).Skills["x"].Tree
	swap.Hook = func(step swap.Step, _ *swap.Swap) error {
		if step == swap.StepCommit {
			return swap.ErrCrash
		}
		return nil
	}
	t.Cleanup(func() { swap.Hook = nil })
	if _, err := f.apply(t, Options{}, nil); !errors.Is(err, swap.ErrCrash) {
		t.Fatalf("err = %v, want the stop", err)
	}
	swap.Hook = nil
	if len(leftovers(t, f.local)) != 1 || len(swap.List(f.d.Dirs.Data)) != 1 {
		t.Fatalf("stopped run left %v, records %v", leftovers(t, f.local), swap.List(f.d.Dirs.Data))
	}
	if _, err := os.Stat(filepath.Join(f.local, "more.md")); err != nil {
		t.Fatalf("new folder not in place: %v", err)
	}
	if f.lock(t).Skills["x"].Tree != before {
		t.Fatal("the stopped run moved the lock")
	}

	out, err := f.apply(t, Options{}, nil)
	if err != nil {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	if l := leftovers(t, f.local); len(l) != 0 {
		t.Fatalf("leftover after the next run: %v", l)
	}
	if n := len(swap.List(f.d.Dirs.Data)); n != 0 {
		t.Fatalf("%d record(s) after the next run", n)
	}
	if !strings.Contains(out, "finished an interrupted swap") {
		t.Fatalf("rerun did not say it finished the swap:\n%s", out)
	}
	if f.lock(t).Skills["x"].Tree == before {
		t.Fatal("the rerun did not move the lock")
	}
	if got := read(t, filepath.Join(f.local, "more.md")); got != "more\n" {
		t.Fatalf("more.md = %q", got)
	}
}
