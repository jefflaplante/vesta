package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/jefflaplante/vesta/internal/engine"
	"github.com/jefflaplante/vesta/internal/plugin"
	"github.com/spf13/cobra"
)

// maxRequest bounds what `conduit call` reads from stdin.
const maxRequest = 1 << 20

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

func conduitPlugin() (*plugin.Plugin, error) {
	e, err := engine.New(cfg)
	if err != nil {
		return nil, err
	}
	return &plugin.Plugin{Engine: e, Version: Version}, nil
}

func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

var conduitManifestCmd = &cobra.Command{
	Use:          "manifest",
	Short:        "Print the plugin manifest",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// A board that is not configured fails here, so Conduit reports the
		// plugin as not loaded instead of offering tools that cannot work.
		p, err := conduitPlugin()
		if err != nil {
			return err
		}
		return printJSON(cmd, p.Manifest())
	},
}

var conduitCallCmd = &cobra.Command{
	Use:          "call <tool>",
	Short:        "Run a tool with a JSON request on stdin",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxRequest+1))
		if err != nil {
			return fmt.Errorf("reading request: %w", err)
		}
		if len(data) > maxRequest {
			return fmt.Errorf("request is larger than %d bytes", maxRequest)
		}
		var req plugin.CallRequest
		if len(data) > 0 {
			if err := json.Unmarshal(data, &req); err != nil {
				return fmt.Errorf("parsing request: %w", err)
			}
		}
		if req.Protocol != 0 && req.Protocol != plugin.ProtocolVersion {
			return fmt.Errorf("protocol %d is not supported (this plugin speaks %d)", req.Protocol, plugin.ProtocolVersion)
		}
		if req.Tool != "" && req.Tool != args[0] {
			return fmt.Errorf("request names tool %q but the command names %q", req.Tool, args[0])
		}
		p := &plugin.Plugin{Version: Version}
		if args[0] != "paths" {
			// paths needs no board, so it answers when one cannot be set up.
			if p, err = conduitPlugin(); err != nil {
				return err
			}
		}
		res, err := p.Call(args[0], req.Args, req.Context)
		if err != nil {
			return err
		}
		return printJSON(cmd, res)
	},
}

var conduitViewCmd = &cobra.Command{
	Use:          "view <name>",
	Short:        "Draw a view as a Conduit surface scene",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := conduitPlugin()
		if err != nil {
			return err
		}
		res, err := p.View(args[0])
		if err != nil {
			return err
		}
		return printJSON(cmd, res)
	},
}

func init() {
	conduitCmd.AddCommand(conduitManifestCmd, conduitCallCmd, conduitViewCmd)
	rootCmd.AddCommand(conduitCmd)
}
