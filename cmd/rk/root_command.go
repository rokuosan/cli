package main

import (
	"github.com/rokuosan/rokuosan/cmd/rk/internal/subcommands"
	"github.com/spf13/cobra"
)

var Command = &cobra.Command{
	Use:           "rk",
	Short:         "CLI for coding agent collaboration and task management",
	SilenceErrors: true,
	SilenceUsage:  true,
}

func init() {
	Command.AddCommand(subcommands.NewSetupLocalprojectCommand())
	Command.AddCommand(subcommands.NewTaskCommand())
}
