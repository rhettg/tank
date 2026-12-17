package main

import (
	"fmt"
	"io"

	"github.com/rhettg/tank/build"
	"github.com/rhettg/tank/internal/host"
	"github.com/rhettg/tank/ui"
	"github.com/spf13/cobra"
)

func inspectHost(cmd *cobra.Command) host.Report {
	dir, _ := build.CacheDir()
	return host.Inspect(cmd.Context(), dir, host.Full)
}

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "doctor",
		Short:        "Check host requirements for building and running VMs",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printDoctor(cmd.OutOrStdout(), inspectHost(cmd))
		},
	}
}

func printDoctor(out io.Writer, r host.Report) error {
	ui.PrintHeader(out, "Host checks")
	for _, c := range r.Checks {
		if c.Passed {
			ui.PrintSuccess(out, "%s", c.Name)
			continue
		}
		ui.PrintError(out, "%s", c.Name)
		ui.PrintStep(out, "%s", c.Hint)
	}
	if !r.Ready() {
		if len(r.Actions) > 0 {
			ui.PrintInfo(out, "Run tank setup to preview changes")
		}
		return fmt.Errorf("host checks failed")
	}
	ui.PrintSuccess(out, "Host checks passed")
	return nil
}

func newSetupCmd() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:          "setup",
		Short:        "Preview host setup or apply changes with sudo",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			r := inspectHost(cmd)
			if len(r.Actions) == 0 {
				return printDoctor(out, r)
			}
			ui.PrintHeader(out, "Host setup")
			for _, a := range r.Actions {
				ui.PrintStep(out, "%s", a)
			}
			if !apply {
				ui.PrintInfo(out, "Preview only. Run tank setup --apply to make changes, then tank doctor to verify")
				return nil
			}
			if err := r.Apply(cmd.Context(), cmd.InOrStdin(), out, cmd.ErrOrStderr()); err != nil {
				return err
			}
			return printDoctor(out, inspectHost(cmd))
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "apply the proposed changes (default is preview)")
	return cmd
}
