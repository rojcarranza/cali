package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type catalogJSON struct {
	SchemaVersion int `json:"schema_version"`
	Skills        []struct {
		Name, Description, Load, Source string
		Loaded                          bool
		Requires                        []string
	} `json:"skills"`
}

// Issue #63: the agent reads the catalog to pick skills for a use case.
func TestCatalogJSON(t *testing.T) {
	repoURL, project := setup(t)
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	mp := filepath.Join(project, "cali.yaml")
	b, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), "    source:", "    load: on-demand\n    requires: [y]\n    source:", 1)
	if edited == string(b) {
		t.Fatalf("manifest has no source line:\n%s", b)
	}
	if err := os.WriteFile(mp, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	read := func() catalogJSON {
		t.Helper()
		code, out, errs := run("catalog", "--json")
		if code != 0 {
			t.Fatalf("catalog: %d out=%q err=%q", code, out, errs)
		}
		var got catalogJSON
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %q", err, out)
		}
		return got
	}

	// Loaded: the folder add made is still there.
	got := read()
	if got.SchemaVersion != 1 || len(got.Skills) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got.Skills[0]
	if s.Name != "x" || s.Description != "X." || s.Load != "on-demand" || !s.Loaded ||
		len(s.Requires) != 1 || s.Requires[0] != "y" || !strings.HasSuffix(s.Source, "//skills/x") {
		t.Fatalf("skill = %+v", s)
	}

	// Not loaded: the description still comes from the pristine store.
	if err := os.RemoveAll(filepath.Join(project, ".claude", "skills", "x")); err != nil {
		t.Fatal(err)
	}
	if s := read().Skills[0]; s.Loaded || s.Description != "X." {
		t.Fatalf("after removing the folder: %+v", s)
	}
}

func TestCatalogDefaultsToAlwaysAndPrintsText(t *testing.T) {
	repoURL, _ := setup(t)
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	code, out, errs := run("catalog")
	if code != 0 {
		t.Fatalf("catalog: %d %q", code, errs)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || fields(lines[0]) != "NAME LOAD LOADED STATE DESCRIPTION" || fields(lines[1]) != "x always yes ok X." {
		t.Fatalf("out = %q", out)
	}
}

func TestCatalogEmptyIsAnEmptyList(t *testing.T) {
	setup(t)
	code, out, errs := run("catalog", "--json")
	if code != 0 {
		t.Fatalf("catalog: %d %q", code, errs)
	}
	var got catalogJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Skills == nil || len(got.Skills) != 0 {
		t.Fatalf("got %+v err=%v out=%q", got, err, out)
	}
}

// Issue #64: the whole loop an agent runs: catalog, load, read the path, unload.
func TestLoadAndUnloadCommands(t *testing.T) {
	repoURL, project := setup(t)
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	mp := filepath.Join(project, "cali.yaml")
	b, _ := os.ReadFile(mp)
	if err := os.WriteFile(mp, []byte(strings.Replace(string(b), "    source:", "    load: on-demand\n    source:", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(project, ".claude", "skills", "x")

	if code, out, errs := run("unload", "x"); code != 0 || !strings.Contains(out, "unloaded x (claude)") {
		t.Fatalf("unload: %d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder still there: %v", err)
	}
	if code, out, errs := run("catalog", "--json"); code != 0 || !strings.Contains(out, `"loaded": false`) {
		t.Fatalf("catalog: %d out=%q err=%q", code, out, errs)
	}
	code, out, errs := run("load", "x")
	if code != 0 || !strings.Contains(out, "loaded x (claude): "+dir) {
		t.Fatalf("load: %d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run("load", "nope"); code != 1 || !strings.Contains(errs, "nope") {
		t.Fatalf("load nope: %d err=%q", code, errs)
	}
	if code, _, _ := run("load"); code == 0 {
		t.Fatal("load with no name must fail")
	}
}
