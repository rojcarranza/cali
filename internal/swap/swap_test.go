package swap

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/skillfs"
)

// Intent: ADR 0016 and the CALI-19 audit, machine 3. One swap replaces a skill
// folder through named steps, one Undo puts it back from any step, and the
// recorded step lets the next run finish or undo a swap that stopped.

func tree(body string) skillfs.Tree {
	return skillfs.Tree{{Path: "SKILL.md", Data: []byte(body)}}
}

func newSwap(t *testing.T, oldBody string) (*Swap, string) {
	t.Helper()
	root := t.TempDir()
	final := filepath.Join(root, "skills", "x")
	if oldBody != "" {
		if err := tree(oldBody).WriteTo(final); err != nil {
			t.Fatal(err)
		}
	}
	return &Swap{Name: "x", Final: final, Data: filepath.Join(root, "data")}, root
}

func body(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

func leftovers(t *testing.T, s *Swap) []string {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Dir(s.Final))
	var out []string
	for _, e := range ents {
		if Leftover(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestSwapRunsEveryStepAndLeavesNothing(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	for _, step := range []func() error{
		func() error { return s.Stage(tree("new\n")) },
		func() error { return s.Aside(tree("old\n")) },
		s.Place,
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if got := body(t, s.Final); got != "new\n" {
		t.Fatalf("folder = %q", got)
	}
	if len(List(s.Data)) != 1 {
		t.Fatal("no record while the old folder still waits")
	}
	if kept, err := s.Finish(); kept || err != nil {
		t.Fatalf("Finish = %v, %v", kept, err)
	}
	if l := leftovers(t, s); len(l) != 0 || len(List(s.Data)) != 0 {
		t.Fatalf("leftovers %v, records %v", l, List(s.Data))
	}
}

// One Undo, from every step it can be called after.
func TestUndoFromEveryStep(t *testing.T) {
	for _, upto := range []string{"stage", "aside", "place"} {
		t.Run(upto, func(t *testing.T) {
			s, _ := newSwap(t, "old\n")
			steps := []struct {
				name string
				run  func() error
			}{
				{"stage", func() error { return s.Stage(tree("new\n")) }},
				{"aside", func() error { return s.Aside(tree("old\n")) }},
				{"place", s.Place},
			}
			for _, st := range steps {
				if err := st.run(); err != nil {
					t.Fatal(err)
				}
				if st.name == upto {
					break
				}
			}
			if err := s.Undo(); err != nil {
				t.Fatal(err)
			}
			if got := body(t, s.Final); got != "old\n" {
				t.Fatalf("folder = %q, want the old one back", got)
			}
			if l := leftovers(t, s); len(l) != 0 || len(List(s.Data)) != 0 {
				t.Fatalf("leftovers %v, records %v", l, List(s.Data))
			}
		})
	}
}

func TestAsideRestoresAFolderThatChanged(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	if err := s.Stage(tree("new\n")); err != nil {
		t.Fatal(err)
	}
	err := s.Aside(tree("something else\n"))
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	if got := body(t, s.Final); got != "old\n" {
		t.Fatalf("folder = %q", got)
	}
}

func TestAsideSaysWhereAFolderIsWhenItCannotGoBack(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	calls := 0
	s.Rename = func(a, b string) error {
		if calls++; calls > 1 {
			return errors.New("denied")
		}
		return os.Rename(a, b)
	}
	err := s.Aside(tree("something else\n"))
	if err == nil || !strings.Contains(err.Error(), ".cali-old-") || errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want the moved-aside path", err)
	}
}

func TestPlaceRefusesAFolderThatAppeared(t *testing.T) {
	s, _ := newSwap(t, "")
	if err := s.Stage(tree("new\n")); err != nil {
		t.Fatal(err)
	}
	if err := tree("theirs\n").WriteTo(s.Final); err != nil {
		t.Fatal(err)
	}
	if err := s.Place(); !errors.Is(err, ErrAppeared) {
		t.Fatalf("err = %v, want ErrAppeared", err)
	}
	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := body(t, s.Final); got != "theirs\n" {
		t.Fatalf("Undo touched a folder it did not place: %q", got)
	}
}

func TestFinishKeepsAnOldFolderThatChanged(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	for _, err := range []error{s.Stage(tree("new\n")), s.Aside(tree("old\n")), s.Place()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.Old(), "late.md"), []byte("late\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept, err := s.Finish(); !kept || err != nil {
		t.Fatalf("Finish = %v, %v, want kept", kept, err)
	}
	if got := body(t, s.Old()); got != "old\n" {
		t.Fatalf("old folder = %q", got)
	}
}

// stopAt makes the swap stop where a killed process would, before step.
func stopAt(t *testing.T, step Step) {
	t.Helper()
	Hook = func(got Step, _ *Swap) error {
		if got == step {
			return ErrCrash
		}
		return nil
	}
	t.Cleanup(func() { Hook = nil })
}

// A swap stopped at each step is finished or undone by the next run (the
// CALI-19 fault: a .cali-old-* folder stayed behind for good).
func TestRecoverSettlesASwapStoppedAtEachStep(t *testing.T) {
	cases := []struct {
		stopBefore Step
		want       string // the folder after recovery
		backedUp   bool
	}{
		{StepAside, "old\n", false}, // staged, not moved
		{StepPlace, "old\n", false}, // moved aside, not placed
		{StepFinish, "new\n", true}, // placed, old waiting
	}
	for _, c := range cases {
		t.Run(string(c.stopBefore), func(t *testing.T) {
			s, _ := newSwap(t, "old\n")
			stopAt(t, c.stopBefore)
			err := s.Stage(tree("new\n"))
			if err == nil {
				if err = s.Aside(tree("old\n")); err == nil {
					if err = s.Place(); err == nil {
						_, err = s.Finish()
					}
				}
			}
			if !errors.Is(err, ErrCrash) {
				t.Fatalf("err = %v, want the stop", err)
			}
			Hook = nil
			if len(leftovers(t, s)) == 0 || len(List(s.Data)) != 1 {
				t.Fatalf("stopped run left %v, records %v", leftovers(t, s), List(s.Data))
			}
			var out bytes.Buffer
			Recover(s.Data, nil, &out)
			if got := body(t, s.Final); got != c.want {
				t.Fatalf("folder = %q, want %q (%s)", got, c.want, out.String())
			}
			if l := leftovers(t, s); len(l) != 0 || len(List(s.Data)) != 0 {
				t.Fatalf("after recovery: leftovers %v, records %v\n%s", l, List(s.Data), out.String())
			}
			if c.backedUp != strings.Contains(out.String(), "backed up at") {
				t.Fatalf("output = %q, backedUp want %v", out.String(), c.backedUp)
			}
		})
	}
}

// Recovery at the stage step says which staging tree it removed, as it does
// for the other steps.
func TestRecoverNamesTheStagingTreeItRemoves(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	if err := s.Stage(tree("new\n")); err != nil {
		t.Fatal(err)
	}
	stopAt(t, StepAside)
	if err := s.Aside(tree("old\n")); !errors.Is(err, ErrCrash) {
		t.Fatalf("err = %v, want the stop", err)
	}
	Hook = nil
	staging := s.staging
	if _, err := os.Stat(filepath.Join(staging, "SKILL.md")); staging == "" || err != nil {
		t.Fatalf("staging tree %q was not written before the stop", staging)
	}
	var out bytes.Buffer
	Recover(s.Data, nil, &out)
	if !strings.Contains(out.String(), staging) {
		t.Fatalf("recovery output %q does not name the staging tree %s", out.String(), staging)
	}
}

// A swap whose folder came back by another hand is named, never overwritten.
func TestRecoverLeavesAMovedAsideFolderWhenTheNameIsTaken(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	stopAt(t, StepPlace)
	if err := s.Stage(tree("new\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.Aside(tree("old\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.Place(); !errors.Is(err, ErrCrash) {
		t.Fatal(err)
	}
	Hook = nil
	if err := tree("theirs\n").WriteTo(s.Final); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Recover(s.Data, nil, &out)
	if got := body(t, s.Final); got != "theirs\n" || !strings.Contains(out.String(), "compare them") {
		t.Fatalf("folder = %q, out = %q", got, out.String())
	}
	if len(List(s.Data)) != 1 {
		t.Fatal("record dropped though the swap is unsettled")
	}
}

// A swap with no new tree (remove, prune, unload) leaves no record behind either.
func TestAsideOnlySwapLeavesNoRecord(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	if err := s.Aside(tree("old\n")); err != nil {
		t.Fatal(err)
	}
	if len(List(s.Data)) != 1 {
		t.Fatal("no record while the folder is moved aside")
	}
	if _, err := s.Finish(); err != nil {
		t.Fatal(err)
	}
	if l := leftovers(t, s); len(l) != 0 || len(List(s.Data)) != 0 {
		t.Fatalf("leftovers %v, records %v", l, List(s.Data))
	}
}

// Review finding: a kept old folder is settled, so no later run deletes it.
func TestKeptOldFolderIsNotRecovered(t *testing.T) {
	s, _ := newSwap(t, "old\n")
	for _, err := range []error{s.Stage(tree("new\n")), s.Aside(tree("old\n")), s.Place()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	old := s.Old()
	if err := os.WriteFile(filepath.Join(old, "late.md"), []byte("late\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept, err := s.Finish(); !kept || err != nil {
		t.Fatalf("Finish = %v, %v", kept, err)
	}
	if len(List(s.Data)) != 0 {
		t.Fatal("record kept for a settled swap")
	}
	Recover(s.Data, nil, nil)
	if _, err := os.Stat(filepath.Join(old, "late.md")); err != nil {
		t.Fatalf("a later run deleted the kept folder: %v", err)
	}
}
