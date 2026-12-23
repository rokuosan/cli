package main

import (
	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/subcommands"
	"github.com/spf13/cobra"
)

var verbose bool

var Command = &cobra.Command{
	Use:           "rk",
	Short:         "The unified toolchain for rokuosan",
	SilenceErrors: true,
	SilenceUsage:  true,
	PersistentPreRun: func(cmd *cobra.Command, _ []string) {
		log := logger.NewWithOptions(logger.Options{
			Writer:  cmd.ErrOrStderr(),
			Verbose: verbose,
		})
		ctx := logger.SetContext(cmd.Context(), log)
		cmd.SetContext(ctx)
		if root := cmd.Root(); root != nil && root != cmd {
			root.SetContext(ctx)
		}
	},
}

func init() {
	Command.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Enable verbose debug logging")
	Command.AddCommand(subcommands.NewSetupLocalprojectCommand())
	Command.AddCommand(subcommands.NewTaskCommand())
}
