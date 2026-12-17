package cmd

import (
	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	"github.com/jefflaplante/vesta/internal/engine"
	vestaplugin "github.com/jefflaplante/vesta/internal/plugin"
	"github.com/spf13/cobra"
)

// pathsInput is what the paths report is about; the root command sets it
// once the config is loaded.
var pathsInput vestaplugin.PathsInput

// vesta is the tools and views, served to a gateway by `vesta conduit` and
// made into the commands by toolCommand. The engine is made from the
// config when a call or a view needs it.
var vesta = vestaplugin.New(vestaplugin.Options{
	Version: Version,
	Engine:  func() (*engine.Engine, error) { return engine.New(cfg) },
	Paths: func() *pathsreport.Report {
		pathsInput.Version = Version
		return vestaplugin.PathsReport(pathsInput)
	},
})

var conduitCmd = &cobra.Command{
	Use:   "conduit",
	Short: "Run as a Conduit plugin (protocol 1)",
	Long: `Conduit runs vesta as a plugin, one short process per request:

  vesta conduit manifest      describe the tools and views
  vesta conduit call <tool>   run a tool: JSON request on stdin, JSON result on stdout
  vesta conduit view <name>   draw a view as a Conduit surface scene

The tools are the commands (vesta send, vesta hold, ...) with the same
arguments. A refusal is {"ok": false, "error": ...} with exit status 0.`,
	Example: `  vesta conduit manifest
  echo '{"protocol":1,"args":{"text":"HELLO"},"context":{"origin":"cli"}}' | vesta conduit call preview
  vesta conduit view board`,
}

// serve answers one request the way the SDK does.
func serve(cmd *cobra.Command, verb ...string) error {
	return vesta.Main(verb, cmd.InOrStdin(), cmd.OutOrStdout())
}

var conduitManifestCmd = &cobra.Command{
	Use:          "manifest",
	Short:        "Print the plugin manifest",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// A board that is not configured fails here (the plugin's Check),
		// so Conduit reports the plugin as not loaded instead of offering
		// tools that cannot work.
		return serve(cmd, "manifest")
	},
}

var conduitCallCmd = &cobra.Command{
	Use:          "call <tool>",
	Short:        "Run a tool with a JSON request on stdin",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return serve(cmd, "call", args[0])
	},
}

var conduitViewCmd = &cobra.Command{
	Use:          "view <name>",
	Short:        "Draw a view as a Conduit surface scene",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return serve(cmd, "view", args[0])
	},
}

func init() {
	conduitCmd.AddCommand(conduitManifestCmd, conduitCallCmd, conduitViewCmd)
	rootCmd.AddCommand(conduitCmd)
}
