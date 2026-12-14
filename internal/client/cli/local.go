package cli

import (
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// addLocalCommands registers the commands that bootstrap executes before
// cobra runs, so help and shell completion list them. Their RunE is only
// reached when cli.Run is used without bootstrap.
func (s *session) addLocalCommands(root *cobra.Command) {
	unavailable := func(*cobra.Command, []string) error { return issue(errcode.CLI001, "unavailable", "") }
	mcp := &cobra.Command{Use: "mcp", Short: s.t("help.mcp"), Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	mcp.AddCommand(&cobra.Command{Use: "serve", Short: s.t("help.mcp-serve"), DisableFlagParsing: true, RunE: unavailable})
	root.AddCommand(
		&cobra.Command{Use: "doctor", Short: s.t("help.doctor"), DisableFlagParsing: true, RunE: unavailable},
		&cobra.Command{Use: "support-bundle", Short: s.t("help.support-bundle"), DisableFlagParsing: true, RunE: unavailable},
		mcp,
	)
}
