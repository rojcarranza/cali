package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/install"
)

// newLoadCmds returns cali load and cali unload (ADR 0011).
func newLoadCmds(out io.Writer, global *bool) []*cobra.Command {
	mk := func(use, short, long string, f func(context.Context, install.Deps, []string) (install.Report, error)) *cobra.Command {
		var only []string
		var from string
		cmd := &cobra.Command{
			Use:   use,
			Short: short,
			Long:  long,
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := validTargets(only); err != nil {
					return err
				}
				d, err := deps(out)
				if err != nil {
					return err
				}
				d.Targets = only
				d.Global = *global
				d.From = from
				_, err = f(cmd.Context(), d, args)
				return err
			},
		}
		targetFlag(cmd, &only)
		if cmd.Name() == "load" {
			cmd.Flags().StringVar(&from, "from", "", "look the skill up in this skills repo only, such as github:owner/repo")
		}
		return cmd
	}
	return []*cobra.Command{
		mk("load <name>...", "Copy on-demand skills into the skills folders and print their paths",
			"Copy the pinned copy of each named skill from cali's store into the skills folders of its targets, "+
				"and print one line per folder with its path. A skill that your cali.yaml does not list yet is looked up in "+
				"the skills repos set up with cali setup, then recorded as load: on-demand and pinned; "+
				"outside a project that names it, it goes into your global cali.yaml. "+
				"A folder that differs is kept, never overwritten (exit 1).", install.Load),
		mk("unload <name>...", "Remove loaded on-demand skills from the skills folders",
			"Remove the folders of each named load: on-demand skill. A folder you edited is kept (exit 1).", install.Unload),
	}
}
