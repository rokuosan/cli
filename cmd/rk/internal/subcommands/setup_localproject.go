package subcommands

import (
	"fmt"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
	"github.com/rokuosan/rokuosan/pkg/localproject"
	"github.com/spf13/cobra"
)

func NewSetupLocalprojectCommand() *cobra.Command {
	var (
		jsonOutput bool
		textOutput bool
	)
	cmd := &cobra.Command{
		Use:   "setup-localproject",
		Short: "Create the repository-local .rokuosan directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			jsonOut, err := shouldOutputJSON(cmd, jsonOutput, textOutput)
			if err != nil {
				return err
			}
			localprojectPath, err := localproject.Setup(cmd.Context(), nil)
			if err != nil {
				return err
			}
			logger.FromContext(cmd.Context()).Debug("Local project setup completed", "path", localprojectPath)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), map[string]string{"path": localprojectPath})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), localprojectPath)
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Force output in JSON format (default when stdout is not a TTY)")
	cmd.Flags().BoolVar(&textOutput, "text", false, "Force output in human-readable text format (default when stdout is a TTY)")
	return cmd
}
