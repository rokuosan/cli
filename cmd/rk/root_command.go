package main

import (
	"github.com/rokuosan/rokuosan/cmd/rk/internal/subcommands"
	"github.com/spf13/cobra"
)

var Command = &cobra.Command{
	Use:           "rk",
	Short:         "The unified toolchain for rokuosan",
	SilenceErrors: true,
	SilenceUsage:  true,
}

func init() {
	Command.AddCommand(subcommands.NewSetupLocalprojectCommand())
	Command.AddCommand(subcommands.NewTaskCommand())
}
