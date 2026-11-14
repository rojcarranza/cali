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
	"github.com/rojcarranza/cali/internal/store"
)

// onDemandEnv syncs skill x from a fixture repo as load: on-demand for both
// targets, so it is pinned and stored but not installed (issue #64).
func onDemandEnv(t *testing.T) (e env, repo string) {
	t.Helper()
	repo = monorepo(t)
	e = newEnv(t)
	writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude", "copilot"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(repo) + "//skills/x", Load: manifest.LoadOnDemand},
	}})
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	return e, repo
}

func folders(e env) (claude, copilot string) {
	return filepath.Join(e.project, ".claude", "skills", "x"), filepath.Join(e.project, ".github", "skills", "x")
}

func TestLoadCopiesPristineAndPrintsPaths(t *testing.T) {
	e, repo := onDemandEnv(t)
	var out bytes.Buffer
	e.deps.Stdout = &out
	rep, err := Load(context.Background(), e.deps, []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	claude, copilot := folders(e)
	want := readTree(t, filepath.Join(repo, "skills", "x"))
	for _, dir := range []string{claude, copilot} {
		if !skillfs.Equal(readTree(t, dir), want) {
			t.Fatalf("%s differs from the pinned skill", dir)
		}
		if !strings.Contains(out.String(), dir) {
			t.Errorf("output %q does not name %s", out.String(), dir)
		}
	}
	if !hasAction(rep, "loaded", "x", "claude", claude) || !hasAction(rep, "loaded", "x", "copilot", copilot) {
		t.Fatalf("report = %+v", rep)
	}

	// Loading again changes nothing and reports the folders as loaded.
	out.Reset()
	rep, err = Load(context.Background(), e.deps, []string{"x"})
	if err != nil || !hasAction(rep, "already loaded", "x", "claude", claude) {
		t.Fatalf("second load: rep=%+v err=%v", rep, err)
	}
}

func TestLoadNeverOverwritesADifferentFolder(t *testing.T) {
	e, _ := onDemandEnv(t)
	claude, _ := folders(e)
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(claude, "SKILL.md")
	if err := os.WriteFile(mine, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Load(context.Background(), e.deps, []string{"x"})
	if !errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want ErrSkipped", err)
	}
	if !hasAction(rep, "kept", "x", "claude", "modified") {
		t.Fatalf("report = %+v", rep)
	}
	if readFile(t, mine) != "mine\n" {
		t.Fatal("the existing folder was overwritten")
	}
}

func TestLoadUnknownOrUnlockedSkillIsAnError(t *testing.T) {
	e, _ := onDemandEnv(t)
	if _, err := Load(context.Background(), e.deps, []string{"nope"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown skill: err = %v", err)
	}
	if err := os.Remove(filepath.Join(e.project, "cali.lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err == nil || !strings.Contains(err.Error(), "cali sync") {
		t.Fatalf("unlocked skill: err = %v, want a hint to run cali sync", err)
	}
}

func TestUnloadRemovesOnlyUnmodifiedFolders(t *testing.T) {
	e, _ := onDemandEnv(t)
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	claude, copilot := folders(e)
	// The user edits the copilot copy; the claude copy stays pristine.
	edit := filepath.Join(copilot, "SKILL.md")
	if err := os.WriteFile(edit, []byte(readFile(t, edit)+"my edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Unload(context.Background(), e.deps, []string{"x"})
	if !errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want ErrSkipped for the edited folder", err)
	}
	if _, err := os.Lstat(claude); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pristine folder not removed: %v", err)
	}
	if !strings.Contains(readFile(t, edit), "my edit") {
		t.Fatal("an edited folder was removed")
	}
	if !hasAction(rep, "unloaded", "x", "claude", "") || !hasAction(rep, "kept", "x", "copilot", "modified") {
		t.Fatalf("report = %+v", rep)
	}
	ents, _ := os.ReadDir(filepath.Dir(claude))
	for _, ent := range ents {
		if strings.HasPrefix(ent.Name(), ".cali-") {
			t.Errorf("leftover %s", ent.Name())
		}
	}

	// Unloading what is not loaded is reported; only the edited folder is a stop.
	rep, err = Unload(context.Background(), e.deps, []string{"x"})
	if !errors.Is(err, ErrSkipped) || !hasAction(rep, "not loaded", "x", "claude", "") {
		t.Fatalf("second unload: rep=%+v err=%v", rep, err)
	}
	if err := os.RemoveAll(copilot); err != nil {
		t.Fatal(err)
	}
	if rep, err = Unload(context.Background(), e.deps, []string{"x"}); err != nil || !hasAction(rep, "not loaded", "x", "copilot", "") {
		t.Fatalf("third unload: rep=%+v err=%v", rep, err)
	}
}

func TestUnloadRefusesAnAlwaysSkill(t *testing.T) {
	r := monorepo(t)
	e := newEnv(t)
	addX(t, e, r)
	if _, err := Unload(context.Background(), e.deps, []string{"x"}); err == nil || !strings.Contains(err.Error(), "on-demand") {
		t.Fatalf("err = %v, want a refusal naming load: on-demand", err)
	}
	if _, err := os.Stat(filepath.Join(e.project, ".claude", "skills", "x")); err != nil {
		t.Fatal("the always skill was removed")
	}
}

// The lock moved on in another home; a loaded folder with no edits to the
// older version it was written from is not modified, so unload removes it.
func TestUnloadRemovesBehindFolder(t *testing.T) {
	e, _ := onDemandEnv(t)
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	lp := filepath.Join(e.project, "cali.lock")
	l, err := lock.Read(lp)
	if err != nil {
		t.Fatal(err)
	}
	const newer = "3333333333333333333333333333333333333333"
	if err := store.Put(e.deps.Dirs.Data, newer, skillfs.Tree{{Path: "SKILL.md", Data: []byte("---\nname: x\ndescription: Newer.\n---\nnewer\n")}}); err != nil {
		t.Fatal(err)
	}
	ent := l.Skills["x"]
	ent.Tree = newer
	l.Skills["x"] = ent
	if err := lock.Write(lp, l); err != nil {
		t.Fatal(err)
	}
	rep, err := Unload(context.Background(), e.deps, []string{"x"})
	if err != nil {
		t.Fatalf("unload: rep=%+v err=%v", rep, err)
	}
	claude, copilot := folders(e)
	for _, dir := range []string{claude, copilot} {
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("behind folder %s not removed: %v", dir, err)
		}
	}
}
