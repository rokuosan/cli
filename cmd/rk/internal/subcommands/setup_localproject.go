package subcommands

import (
	"fmt"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/localproject"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
	"github.com/spf13/cobra"
)

func NewSetupLocalprojectCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "setup-localproject",
		Short: "Create the repository-local .rokuosan directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			localprojectPath, err := localproject.Setup(cmd.Context(), nil)
			if err != nil {
				return err
			}
			logger.FromContext(cmd.Context()).Debug("Local project setup completed", "path", localprojectPath)
			if jsonOutput {
				return writeJSON(cmd.OutOrStdout(), map[string]string{"path": localprojectPath})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), localprojectPath)
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output JSON")
	return cmd
}
