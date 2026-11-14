package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/skillstate"
	"github.com/rojcarranza/cali/internal/status"
)

// Agent mode is for AI agents that run cali in a terminal (AXI rules 4-7, 9):
// it never prompts, usage errors exit 2, and text output opens with totals
// and ends with the next command to run.
const (
	agentEnv      = "CALI_AGENT"
	exitUsage     = 2
	agentFlagName = "agent"
)

// agentMode is set for each run by newRoot and the persistent pre-run hook.
var agentMode bool

// ranCommand is set once a command's RunE is about to run, so an error before
// that point (unknown flag, unknown command, wrong argument count) is a usage error.
var ranCommand bool

func agentFromEnv() bool {
	v := os.Getenv(agentEnv)
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

func wantsAgent(args []string) bool {
	return agentFromEnv() || slices.Contains(args, "--"+agentFlagName)
}

func agentPreRun(flag *bool) func(*cobra.Command, []string) error {
	return func(*cobra.Command, []string) error {
		ranCommand = true
		agentMode = *flag || agentFromEnv()
		return nil
	}
}

// listTotals is the first line of list in agent mode.
func listTotals(n int) string {
	if n == 0 {
		return "0 skills\nnext: cali add <source>\n"
	}
	return fmt.Sprintf("%d skills\n", n)
}

// nextOrder is which state's hint wins when several are present: what blocks
// an install first, what only moves forward last.
var nextOrder = []skillstate.Name{
	skillstate.Missing, skillstate.Unlocked, skillstate.SourceChanged, skillstate.Foreign,
	skillstate.Behind, skillstate.RefChanged, skillstate.BehindOnDemand, skillstate.BaseLost, skillstate.Modified,
}

// statusTotals summarises rows as "N skills: 2 ok, 1 outdated" and returns the next command, if any.
// The command comes from skillstate.Table, the same table status and sync read.
func statusTotals(rows []status.Row) (line, next string) {
	skills := map[string]bool{}
	counts := map[status.State]int{}
	first := map[skillstate.Name]string{} // first skill in each named state
	for _, r := range rows {
		skills[r.Skill] = true
		for _, s := range r.States {
			counts[s]++
		}
		if _, ok := first[r.Name]; !ok && r.Name != "" {
			first[r.Name] = r.Skill
		}
	}
	if len(skills) == 0 {
		return "0 skills\n", "cali add <source>"
	}
	var parts []string
	for s, n := range counts {
		parts = append(parts, fmt.Sprintf("%d %s", n, s))
	}
	sort.Strings(parts)
	for _, n := range nextOrder {
		if sk, ok := first[n]; ok {
			next = skillstate.Table[n].Hint(sk)
			break
		}
	}
	if next == "" && counts[status.Outdated] > 0 {
		next = "cali update --apply"
	}
	return fmt.Sprintf("%d skills: %s\n", len(skills), strings.Join(parts, ", ")), next
}

func writeNext(w io.Writer, next string) {
	if next != "" {
		_, _ = fmt.Fprintf(w, "next: %s\n", next)
	}
}
