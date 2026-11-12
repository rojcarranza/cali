package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connect serves the catalog of the current project and returns a client session.
func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	d, err := deps(os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	d.Stdout = nil
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := newMCPServer(d, false).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, into any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError && into != nil {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	return res
}

// Issue #71: an agent app that speaks MCP searches the catalog and loads a
// skill with typed tools, over the same code as cali catalog and cali load.
func TestMCPSearchAndLoad(t *testing.T) {
	repoURL, project := setup(t)
	if code, _, errs := run("add", repoURL+"//skills/x", "--target", "claude"); code != 0 {
		t.Fatalf("add: %d %q", code, errs)
	}
	mp := filepath.Join(project, "cali.yaml")
	b, _ := os.ReadFile(mp)
	edited := strings.Replace(string(b), "    source:", "    load: on-demand\n    source:", 1)
	if err := os.WriteFile(mp, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(project, ".claude", "skills", "x")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	cs := connect(t)

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("tools = %+v, err = %v", tools, err)
	}

	var found searchOut
	call(t, cs, "search_skills", map[string]any{"query": "x."}, &found)
	if len(found.Skills) != 1 || found.Skills[0].Name != "x" || found.Skills[0].Description != "X." ||
		found.Skills[0].Load != "on-demand" || found.Skills[0].Loaded {
		t.Fatalf("search = %+v", found)
	}
	call(t, cs, "search_skills", map[string]any{"query": "nothing matches this"}, &found)
	if len(found.Skills) != 0 {
		t.Fatalf("search for nothing = %+v", found)
	}

	var loaded loadOut
	call(t, cs, "load_skill", map[string]any{"names": []string{"x"}}, &loaded)
	if len(loaded.Folders) != 1 || loaded.Folders[0].Result != "loaded" || loaded.Folders[0].Path != folder ||
		loaded.Folders[0].SkillMD != filepath.Join(folder, "SKILL.md") {
		t.Fatalf("load = %+v", loaded)
	}
	if _, err := os.Stat(filepath.Join(folder, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	call(t, cs, "search_skills", nil, &found)
	if !found.Skills[0].Loaded {
		t.Fatalf("after load: %+v", found)
	}

	// A modified folder is kept, as with cali load (VISION.md: edits are never lost).
	if err := os.WriteFile(filepath.Join(folder, "SKILL.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	call(t, cs, "load_skill", map[string]any{"names": []string{"x"}}, &loaded)
	if loaded.Folders[0].Result != "kept" {
		t.Fatalf("load of edited folder = %+v", loaded)
	}
	if got, _ := os.ReadFile(filepath.Join(folder, "SKILL.md")); string(got) != "mine" {
		t.Fatalf("edit lost: %q", got)
	}

	// An unknown name is a tool error, not a crash.
	if res := call(t, cs, "load_skill", map[string]any{"names": []string{"nope"}}, nil); !res.IsError {
		t.Fatal("unknown skill should be a tool error")
	}
}

func TestSearchRowsRanksByMatchedWords(t *testing.T) {
	rows := []catalogRow{
		{Name: "a", Description: "write tests"},
		{Name: "b", Description: "write go tests"},
		{Name: "c", Description: "draw"},
	}
	got := searchRows(rows, "Go tests")
	if len(got) != 2 || got[0].Name != "b" || got[1].Name != "a" {
		t.Fatalf("got %+v", got)
	}
	if len(searchRows(rows, "")) != 3 {
		t.Fatal("empty query should list all")
	}
}
