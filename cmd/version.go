package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	RunE: func(cmd *cobra.Command, args []string) error {
		if jsonFlag {
			return printResult(cmd, map[string]any{"version": Version, "commit": Commit, "built": BuildDate})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "vesta %s (%s) built %s\n", Version, Commit, BuildDate)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
