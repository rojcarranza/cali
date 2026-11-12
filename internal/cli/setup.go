package cli

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/dirs"
	"github.com/rojcarranza/cali/internal/install"
)

// selfSkillSpec is where cali setup gets cali's own skill. Tests replace it.
var selfSkillSpec = "github:rojcarranza/cali//skills/cali"

func newSetupCmd(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "setup <repo>",
		Short: "Set up a skills repo that cali load looks in, once per computer",
		Long: "Add the skills repo (such as github:owner/skills) to sources in your global cali.yaml, creating it when missing, " +
			"and install cali's own skill. Afterwards cali load <name> finds a skill of that repo from any folder, records it in " +
			"your global cali.yaml and cali.lock and copies it in. In WSL it also saves your Windows home, so load, unload, sync, update, status, list and remove with -g cover " +
			"both it (VS Code, JetBrains) and the WSL home (Copilot CLI, Claude Code). Running it again changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := deps(out)
			if err != nil {
				return err
			}
			d.Global = true
			res, err := install.Setup(cmd.Context(), d, install.SetupRequest{Repo: args[0], Self: selfSkillSpec})
			if err != nil {
				return err
			}
			if res.SelfInstalled {
				_, _ = fmt.Fprintln(out, "installed the cali skill")
			}
			wsl := runtime.GOOS == "linux" && os.Getenv("WSL_DISTRO_NAME") != "" && !windowsHome
			if !wsl {
				_, _ = fmt.Fprintf(out, "loads go to %s\n", d.Dirs.Home)
				return nil
			}
			w, werr := dirs.WindowsHome(os.Getenv, dirsFS)
			if werr != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: no Windows home saved, loads go to %s only: %v\n", d.Dirs.Home, werr)
				return nil
			}
			// Give the Windows home what the WSL home has, the cali skill included,
			// and save it only after that worked, so a rerun tries again.
			var soft error // a skipped skill must not keep the home from being saved
			if res.SourceAdded || res.SelfInstalled || dirs.SavedWindowsHome(d.Dirs.Data) != w {
				homeOverride = w
				defer func() { homeOverride = "" }()
				d2, err := deps(out)
				if err != nil {
					return err
				}
				d2.Global = true
				if _, err := install.Sync(cmd.Context(), d2, false); err != nil {
					if !isSoft(err) {
						return err
					}
					soft = err
				}
			}
			if changed, err := dirs.SaveWindowsHome(d.Dirs.Data, w); err != nil {
				return err
			} else if changed {
				_, _ = fmt.Fprintf(out, "saved your Windows home %s\n", w)
			}
			_, _ = fmt.Fprintf(out, "loads go to %s (Copilot CLI, Claude Code) and %s (VS Code, JetBrains)\n", d.Dirs.Home, w)
			return soft
		},
	}
}
