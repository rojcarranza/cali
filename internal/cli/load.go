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
				_, err = f(cmd.Context(), d, args)
				return err
			},
		}
		targetFlag(cmd, &only)
		return cmd
	}
	return []*cobra.Command{
		mk("load <name>...", "Copy on-demand skills into the skills folders and print their paths",
			"Copy the pinned copy of each named skill from cali's store into the skills folders of its targets, "+
				"and print one line per folder with its path. A folder that differs is kept, never overwritten (exit 1). "+
				"Run cali catalog first to see what is available.", install.Load),
		mk("unload <name>...", "Remove loaded on-demand skills from the skills folders",
			"Remove the folders of each named load: on-demand skill. A folder you edited is kept (exit 1).", install.Unload),
	}
}
