package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/skillfs"
)

// Issue #65: skills/cali/SKILL.md is the /cali orchestrator. It must stay a
// valid skill, and it must only tell the agent to run cali commands that exist.
func TestCaliSkillIsAValidOrchestrator(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "cali", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	fm, err := skillfs.ParseFrontmatter(data)
	if err != nil {
		t.Fatal(err)
	}
	if fm.Name != "cali" {
		t.Errorf("name = %q, want cali", fm.Name)
	}
	if n := len(fm.Description); n == 0 || n > 1024 {
		t.Errorf("description is %d characters, want 1 to 1024", n)
	}
	// Claude-only keys are flagged by cali doctor in Copilot.
	for _, k := range []string{"allowed-tools", "model", "effort", "context", "agent", "hooks", "shell", "paths"} {
		if slices.Contains(fm.Keys, k) {
			t.Errorf("frontmatter key %q is Claude-only", k)
		}
	}

	root := newRoot(new(strings.Builder))
	known := map[string]bool{}
	for _, c := range root.Commands() {
		known[c.Name()] = true
	}
	body := string(data)
	for _, want := range []string{"cali catalog", "cali load", "cali unload", "$ARGUMENTS"} {
		if !strings.Contains(body, want) {
			t.Errorf("SKILL.md never mentions %q", want)
		}
	}
	for _, m := range regexp.MustCompile("`cali ([a-z-]+)").FindAllStringSubmatch(body, -1) {
		if !known[m[1]] {
			t.Errorf("SKILL.md runs `cali %s`, which is not a cali command", m[1])
		}
	}
}
