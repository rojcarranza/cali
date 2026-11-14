package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/install"
	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
)

// CALI-19 machine 4: a ref-only change is its own outcome, shown as such in
// the text and the JSON and written by apply (it used to read "up to date" and
// "noop": true while --apply rewrote the lock).
func refOnlyFixture(t *testing.T) fx {
	f := setup(t, "x", map[string]string{"SKILL.md": skillMD("x", "one\n")})
	git(t, f.repo, "tag", "v1")
	f.editScope(t, func(s *manifest.Skill) { s.Ref = "v1" }, nil)
	return f
}

func TestRefOnlyChangeIsItsOwnOutcome(t *testing.T) {
	f := refOnlyFixture(t)
	p := f.plan(t)
	if len(p.Skills) != 1 || p.Skills[0].Outcome != RefOnly {
		t.Fatalf("proposal = %+v", p.Skills)
	}
	var text bytes.Buffer
	if err := p.WriteText(&text); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text.String(), "up to date") || !strings.Contains(text.String(), "x: ref (default) -> v1, same files; only cali.lock changes\n") ||
		!strings.Contains(text.String(), "1 skill(s) to update") {
		t.Fatalf("text = %q", text.String())
	}
	var js bytes.Buffer
	if err := p.WriteJSON(&js); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Skills []struct {
			Outcome string
			Noop    bool
		}
	}
	if err := json.Unmarshal(js.Bytes(), &got); err != nil || len(got.Skills) != 1 || got.Skills[0].Outcome != "ref-only" || got.Skills[0].Noop {
		t.Fatalf("json = %s (%v)", js.String(), err)
	}
}

func TestUnlockedSkillIsInTextAndJSON(t *testing.T) {
	f := setup(t, "x", map[string]string{"SKILL.md": skillMD("x", "one\n")})
	loc, err := install.Locate(f.d, false)
	if err != nil {
		t.Fatal(err)
	}
	l := f.lock(t)
	delete(l.Skills, "x")
	if err := lock.Write(loc.LockPath, l); err != nil {
		t.Fatal(err)
	}
	p := f.plan(t)
	if len(p.Skills) != 1 || p.Skills[0].Outcome != Unlocked || !p.Skipped() {
		t.Fatalf("proposal = %+v", p.Skills)
	}
	var js bytes.Buffer
	if err := p.WriteJSON(&js); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Skills []struct{ Name, Outcome, Problem string }
	}
	if err := json.Unmarshal(js.Bytes(), &got); err != nil || len(got.Skills) != 1 || got.Skills[0].Name != "x" ||
		got.Skills[0].Outcome != "unlocked" || !strings.Contains(got.Skills[0].Problem, "cali sync") {
		t.Fatalf("json = %s (%v)", js.String(), err)
	}
	if _, err := f.apply(t, Options{}, nil); !errors.Is(err, install.ErrSkipped) {
		t.Fatalf("apply err = %v, want ErrSkipped", err)
	}
}

func TestApplyRefOnlyWritesLockOnly(t *testing.T) {
	f := refOnlyFixture(t)
	out, err := f.apply(t, Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "updated x ref (default) -> v1 (lock only)\n"; out != want {
		t.Fatalf("apply output = %q, want %q", out, want)
	}
	if got := f.lock(t).Skills["x"].Ref; got != "v1" {
		t.Fatalf("lock ref = %q, want v1", got)
	}
	if _, err := Plan(context.Background(), f.d, Options{}); err != nil {
		t.Fatal(err)
	}
	if p := f.plan(t); p.Skills[0].Outcome != UpToDate {
		t.Fatalf("after apply = %s, want up-to-date", p.Skills[0].Outcome)
	}
}
