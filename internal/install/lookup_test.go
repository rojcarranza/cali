package install

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/skillfs"
)

// globalEnv has a global cali.yaml that lists only the skills repos in sources.
func globalEnv(t *testing.T, sources ...string) (e env, cfg string) {
	t.Helper()
	e = newEnv(t)
	e.deps.Global = true
	cfg = filepath.Join(e.deps.Dirs.Config, "cali.yaml")
	writeManifest(t, cfg, manifest.Manifest{Version: 1, Targets: []string{"claude", "copilot"}, Sources: sources, Skills: map[string]manifest.Skill{}})
	return e, cfg
}

// ADR 0013: "cali load x" with no flags finds x in a skills repo, records
// load: on-demand and a lock pin in the global files, and copies it into both targets.
func TestLoadFindsSkillInSourcesAndRecordsIt(t *testing.T) {
	r := monorepo(t)
	e, cfg := globalEnv(t, fileURL(r))
	var out bytes.Buffer
	e.deps.Stdout = &out
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, cfg)
	if sk := m.Skills["x"]; !sk.OnDemand() || sk.Source != fileURL(r)+"//skills/x" {
		t.Fatalf("recorded %+v", sk)
	}
	l, err := lock.Read(filepath.Join(filepath.Dir(cfg), "cali.lock"))
	if err != nil || l.Skills["x"].Commit == "" {
		t.Fatalf("lock %+v err %v", l, err)
	}
	want := readTree(t, filepath.Join(r, "skills", "x"))
	for _, d := range []string{".claude", ".copilot"} {
		dir := filepath.Join(e.deps.Dirs.Home, d, "skills", "x")
		if !skillfs.Equal(readTree(t, dir), want) {
			t.Errorf("%s differs", dir)
		}
		if !strings.Contains(out.String(), dir) {
			t.Errorf("output %q does not name %s", out.String(), dir)
		}
	}
	if exists(filepath.Join(e.project, ".claude")) {
		t.Error("wrote into the project")
	}
}

// A project whose cali.yaml names the skill keeps its own scope.
func TestLoadWithoutFlagsKeepsProjectThatNamesSkill(t *testing.T) {
	r := monorepo(t)
	e, cfg := globalEnv(t, fileURL(r))
	e.deps.Global = false
	writeManifest(t, filepath.Join(e.project, "cali.yaml"), manifest.Manifest{Version: 1, Targets: []string{"claude"}, Skills: map[string]manifest.Skill{
		"x": {Source: fileURL(r) + "//skills/x", Load: manifest.LoadOnDemand},
	}})
	if _, err := Sync(context.Background(), e.deps, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(e.project, ".claude", "skills", "x")) {
		t.Error("not loaded in the project")
	}
	if _, ok := readManifest(t, cfg).Skills["x"]; ok {
		t.Error("recorded in the global cali.yaml")
	}
}

func TestLoadSecondTimeNeedsNoFetchAndUnloadKeepsRecord(t *testing.T) {
	r := monorepo(t)
	e, cfg := globalEnv(t, fileURL(r))
	ctx := context.Background()
	if _, err := Load(ctx, e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Unload(ctx, e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(e.deps.Dirs.Home, ".claude", "skills", "x")) {
		t.Fatal("still loaded")
	}
	if !readManifest(t, cfg).Skills["x"].OnDemand() {
		t.Fatal("unload dropped the record")
	}
	if err := os.RemoveAll(r); err != nil { // the repo is gone: only the store can serve now
		t.Fatal(err)
	}
	if _, err := Load(ctx, e.deps, []string{"x"}); err != nil {
		t.Fatalf("second load fetched: %v", err)
	}
}

// Q5: a repo that keeps a cali.yaml list is read leniently: `.//` means the
// repo itself, a skill of another repo is pinned there, and unknown fields are
// skipped with a warning.
func TestLoadFindsSkillThroughSourceCaliYaml(t *testing.T) {
	other := repo(t, "other", map[string]string{"skills/zed/SKILL.md": skillMD("zed")})
	r := repo(t, "list-repo", map[string]string{
		".claude/skills/w/SKILL.md":   skillMD("w"),   // an installed copy
		".claude/skills/zed/SKILL.md": skillMD("zed"), // a stale one: the list outranks it
		"cali.yaml": "version: 1\nfuture: 1\nskills:\n  zed:\n    source: " + fileURL(other) + "//skills/zed\n    colour: red\n" +
			"  w:\n    source: .//.claude/skills/w\n",
	})
	e, cfg := globalEnv(t, fileURL(r))
	var warn bytes.Buffer
	e.deps.Warn = &warn
	if _, err := Load(context.Background(), e.deps, []string{"zed", "w"}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, cfg)
	if sk := m.Skills["zed"]; sk.Source != fileURL(other)+"//skills/zed" || !sk.OnDemand() {
		t.Fatalf("zed recorded %+v", sk)
	}
	if sk := m.Skills["w"]; sk.Source != fileURL(r)+"//.claude/skills/w" || !sk.OnDemand() {
		t.Fatalf("w recorded %+v", sk)
	}
	for _, w := range []string{"future", "colour"} {
		if !strings.Contains(warn.String(), w) {
			t.Errorf("no warning about %s: %q", w, warn.String())
		}
	}
}

func TestLoadNameInTwoSourcesStopsAndFromPicks(t *testing.T) {
	a, b := monorepo(t), monorepo(t)
	e, cfg := globalEnv(t, fileURL(a), fileURL(b))
	_, err := Load(context.Background(), e.deps, []string{"x"})
	if err == nil || !strings.Contains(err.Error(), "--from") {
		t.Fatalf("want a --from hint, got %v", err)
	}
	if _, ok := readManifest(t, cfg).Skills["x"]; ok {
		t.Fatal("recorded despite the ambiguity")
	}
	e.deps.From = fileURL(b)
	if _, err := Load(context.Background(), e.deps, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := readManifest(t, cfg).Skills["x"].Source; got != fileURL(b)+"//skills/x" {
		t.Fatalf("source %s", got)
	}
}

func TestLoadNameInNoSourceSuggestsFind(t *testing.T) {
	e, cfg := globalEnv(t, fileURL(monorepo(t)))
	_, err := Load(context.Background(), e.deps, []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), "cali find nope") {
		t.Fatalf("got %v", err)
	}
	if _, ok := readManifest(t, cfg).Skills["nope"]; ok {
		t.Fatal("recorded")
	}
}

func TestSetupAddsSourceInstallsSelfAndIsIdempotent(t *testing.T) {
	r := monorepo(t)
	self := repo(t, "self", map[string]string{"skills/cali/SKILL.md": skillMD("cali")})
	e := newEnv(t)
	req := SetupRequest{Repo: fileURL(r), Self: fileURL(self) + "//skills/cali"}
	ctx := context.Background()
	res, err := Setup(ctx, e.deps, req)
	if err != nil || !res.Created || !res.SourceAdded || !res.SelfInstalled {
		t.Fatalf("first: %+v %v", res, err)
	}
	cfg := filepath.Join(e.deps.Dirs.Config, "cali.yaml")
	before := readFile(t, cfg)
	lockBefore := readFile(t, filepath.Join(filepath.Dir(cfg), "cali.lock"))
	if !exists(filepath.Join(e.deps.Dirs.Home, ".claude", "skills", "cali", "SKILL.md")) {
		t.Fatal("cali skill not installed")
	}
	res, err = Setup(ctx, e.deps, req)
	if err != nil || res.SourceAdded || res.SelfInstalled || res.Created {
		t.Fatalf("rerun: %+v %v", res, err)
	}
	if readFile(t, cfg) != before || readFile(t, filepath.Join(filepath.Dir(cfg), "cali.lock")) != lockBefore {
		t.Fatal("rerun changed files")
	}
	if got := readManifest(t, cfg).Sources; len(got) != 1 || got[0] != fileURL(r) {
		t.Fatalf("sources %v", got)
	}
	if _, err := Setup(ctx, e.deps, SetupRequest{Repo: "not a repo"}); err == nil {
		t.Fatal("accepted a bad repo")
	}
}
