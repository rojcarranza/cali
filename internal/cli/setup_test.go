package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/dirs"
)

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	r := filepath.Join(t.TempDir(), "r")
	for p, c := range files {
		fp := filepath.Join(r, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fp, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, r, "init", "-q", "-b", "main")
	gitRun(t, r, "add", ".")
	gitRun(t, r, "commit", "-q", "-m", "one")
	return "file://" + filepath.ToSlash(r)
}

func skill(name string) string {
	return "---\nname: " + name + "\ndescription: The " + name + " skill.\n---\nbody\n"
}

// The captain's flow: cali setup <repo> once, then cali load <name> from any folder.
func TestSetupThenLoadFromAnyFolder(t *testing.T) {
	repoURL, _ := setup(t) // repoURL holds skills/x
	selfURL := gitRepo(t, map[string]string{"skills/cali/SKILL.md": skill("cali")})
	old := selfSkillSpec
	selfSkillSpec = selfURL + "//skills/cali"
	t.Cleanup(func() { selfSkillSpec = old })

	code, out, errs := run("setup", repoURL)
	if code != 0 || !strings.Contains(out, "added") || !strings.Contains(out, "loads go to") {
		t.Fatalf("setup: code=%d out=%q err=%q", code, out, errs)
	}
	home := os.Getenv("HOME")
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "cali", "SKILL.md")); err != nil {
		t.Fatalf("cali skill: %v", err)
	}
	cfg := filepath.Join(os.Getenv("CALI_CONFIG_DIR"), "cali.yaml")
	before := string(mustRead(t, cfg))
	if code, out, _ := run("setup", repoURL); code != 0 || !strings.Contains(out, "already") {
		t.Fatalf("rerun: code=%d out=%q", code, out)
	}
	if string(mustRead(t, cfg)) != before {
		t.Fatal("rerun changed cali.yaml")
	}

	code, out, errs = run("load", "x")
	if code != 0 || !strings.Contains(out, filepath.Join(home, ".claude", "skills", "x")) {
		t.Fatalf("load: code=%d out=%q err=%q", code, out, errs)
	}
	if !strings.Contains(string(mustRead(t, cfg)), "on-demand") {
		t.Fatalf("not recorded:\n%s", mustRead(t, cfg))
	}
	if code, _, errs := run("load", "nope"); code != 1 || !strings.Contains(errs, "cali find nope") {
		t.Fatalf("unknown: code=%d err=%q", code, errs)
	}
}

func fakeWSL(t *testing.T, winHome string) {
	t.Helper()
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	old := dirsFS
	dirsFS = dirs.FS{Exists: pathExists, IsDir: pathIsDir, Profile: func() string { return winHome }}
	t.Cleanup(func() { dirsFS = old })
}

// In WSL after setup, -g commands cover both homes and JSON rows name the home.
func TestWSLCommandsCoverBothHomes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the both-homes mode is for WSL, which is Linux")
	}
	repoURL, _ := setup(t)
	win := filepath.Join(t.TempDir(), "Users", "me")
	if err := os.MkdirAll(win, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeWSL(t, win)
	old := selfSkillSpec
	selfSkillSpec = ""
	t.Cleanup(func() { selfSkillSpec = old })

	code, out, errs := run("setup", repoURL)
	if code != 0 || !strings.Contains(out, win) {
		t.Fatalf("setup: code=%d out=%q err=%q", code, out, errs)
	}
	if got := dirs.SavedWindowsHome(os.Getenv("CALI_DATA_DIR")); got != win {
		t.Fatalf("saved home %q", got)
	}
	if code, out, errs := run("load", "x"); code != 0 {
		t.Fatalf("load: code=%d out=%q err=%q", code, out, errs)
	}
	home := os.Getenv("HOME")
	for _, h := range []string{home, win} {
		if _, err := os.Stat(filepath.Join(h, ".claude", "skills", "x", "SKILL.md")); err != nil {
			t.Errorf("not loaded in %s: %v", h, err)
		}
	}
	code, out, errs = run("status", "-g", "--offline", "--json")
	if code != 0 {
		t.Fatalf("status: code=%d out=%q err=%q", code, out, errs)
	}
	var doc struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	seen := map[any]bool{}
	for _, r := range doc.Rows {
		seen[r["home"]] = true
	}
	if !seen["wsl"] || !seen["windows"] {
		t.Fatalf("rows name %v:\n%s", seen, out)
	}
	if code, _, errs := run("remove", "-g", "x"); code != 0 {
		t.Fatalf("remove: %d %s", code, errs)
	}
	for _, h := range []string{home, win} {
		if _, err := os.Stat(filepath.Join(h, ".claude", "skills", "x")); !os.IsNotExist(err) {
			t.Errorf("remove left it in %s", h)
		}
	}
	if strings.Contains(string(mustRead(t, filepath.Join(os.Getenv("CALI_CONFIG_DIR"), "cali.yaml"))), "on-demand") {
		t.Error("remove kept the record")
	}
	if code, _, errs := run("load", "x"); code != 0 {
		t.Fatalf("reload: %d %s", code, errs)
	}
	if code, _, errs := run("unload", "-g", "x"); code != 0 {
		t.Fatalf("unload: %d %s", code, errs)
	}
	for _, h := range []string{home, win} {
		if _, err := os.Stat(filepath.Join(h, ".claude", "skills", "x")); !os.IsNotExist(err) {
			t.Errorf("still loaded in %s", h)
		}
	}
}

func TestUnknownFieldInCaliYamlNamesFieldAndUpdate(t *testing.T) {
	setup(t)
	cfg := filepath.Join(os.Getenv("CALI_CONFIG_DIR"), "cali.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("version: 1\nflavour: mint\nskills: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errs := run("list", "-g")
	if code != 1 || !strings.Contains(errs, "flavour") || !strings.Contains(errs, updateCommand) || !strings.Contains(errs, version) {
		t.Fatalf("code=%d err=%q", code, errs)
	}
}

func TestBuildVersion(t *testing.T) {
	set := func(kv ...string) *debug.BuildInfo {
		bi := &debug.BuildInfo{}
		for i := 0; i+1 < len(kv); i += 2 {
			bi.Settings = append(bi.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return bi
	}
	if got := buildVersion(set("vcs.revision", "0123456789abcdef0123", "vcs.modified", "false"), true); got != "0123456789ab" {
		t.Errorf("make install: %q", got)
	}
	if got := buildVersion(set("vcs.revision", "0123456789abcdef0123", "vcs.modified", "true"), true); got != "0123456789ab-dirty" {
		t.Errorf("dirty: %q", got)
	}
	bi := set()
	bi.Main.Version = "v0.0.0-20261112101010-0123456789ab" // go install: a pseudo-version ends in the commit
	if got := buildVersion(bi, true); got != bi.Main.Version {
		t.Errorf("go install: %q", got)
	}
	if got := buildVersion(&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true); got != "dev" {
		t.Errorf("devel: %q", got)
	}
	if got := buildVersion(nil, false); got != "dev" {
		t.Errorf("none: %q", got)
	}
}

// sync -g --prune in a project uses the project's cali.yaml and lock, and
// prunes both homes.
func TestWSLPruneInProjectCoversBothHomes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the both-homes mode is for WSL, which is Linux")
	}
	repoURL, project := setup(t)
	win := filepath.Join(t.TempDir(), "Users", "me")
	if err := os.MkdirAll(win, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeWSL(t, win)
	old := selfSkillSpec
	selfSkillSpec = ""
	t.Cleanup(func() { selfSkillSpec = old })
	if code, out, errs := run("setup", repoURL); code != 0 {
		t.Fatalf("setup: %d %q %q", code, out, errs)
	}
	pm := filepath.Join(project, "cali.yaml")
	if err := os.WriteFile(pm, []byte("version: 1\ntargets: [claude]\nskills:\n  x:\n    source: "+repoURL+"//skills/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run("sync", "-g"); code != 0 {
		t.Fatalf("sync: %d %q %q", code, out, errs)
	}
	home := os.Getenv("HOME")
	for _, h := range []string{home, win} {
		if _, err := os.Stat(filepath.Join(h, ".claude", "skills", "x")); err != nil {
			t.Fatalf("not synced to %s: %v", h, err)
		}
	}
	if err := os.WriteFile(pm, []byte("version: 1\ntargets: [claude]\nskills: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run("sync", "-g", "--prune"); code != 0 {
		t.Fatalf("prune: %d %q %q", code, out, errs)
	}
	for _, h := range []string{home, win} {
		if _, err := os.Stat(filepath.Join(h, ".claude", "skills", "x")); !os.IsNotExist(err) {
			t.Errorf("prune left x in %s", h)
		}
	}
}
