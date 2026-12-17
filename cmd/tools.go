package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	sdk "github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/vesta/internal/parser"
	"github.com/spf13/cobra"
)

var jsonFlag bool

// Every tool of the plugin is a command: `vesta hold --on --minutes 60`,
// `vesta schedule_add "LUNCH" --at 12:00 --repeat weekdays`. The gateway
// is offered the same tools with the same arguments. A command is a call
// from origin cli.
func init() {
	for _, t := range vesta.Manifest().Tools {
		rootCmd.AddCommand(toolCommand(t))
	}
	rootCmd.PersistentFlags().BoolVar(&jsonFlag, "json", false, "print the result's data as JSON")
}

// printResult prints v the way every command prints with --json.
func printResult(cmd *cobra.Command, v any) error {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), string(out))
	return nil
}

// noJSON refuses --json on a command that prints no result, so that a
// script is not left parsing a sentence.
func noJSON(cmd *cobra.Command) error {
	if jsonFlag {
		return fmt.Errorf("--json does not apply to `%s`: it prints no result", cmd.CommandPath())
	}
	return nil
}

func flagName(prop string) string { return strings.ReplaceAll(prop, "_", "-") }

// arg is the argument a tool's command takes without a flag (Tool.Arg).
func arg(name string) string {
	for _, t := range vesta.Tools {
		if t.Name == name {
			return t.Arg
		}
	}
	return ""
}

// prop is one argument of a tool, read from its schema.
type prop struct{ name, typ, desc string }

func props(t protocol.Tool) []prop {
	raw, _ := t.InputSchema["properties"].(map[string]any)
	out := make([]prop, 0, len(raw))
	for name, v := range raw {
		p, _ := v.(map[string]any)
		typ, _ := p["type"].(string) // a scalar has a list of types: a string flag
		desc, _ := p["description"].(string)
		out = append(out, prop{name, typ, desc})
	}
	return out
}

func toolCommand(t protocol.Tool) *cobra.Command {
	positional := arg(t.Name)
	use := t.Name
	if positional != "" {
		use += " [" + positional + "]"
	}
	maxArgs := 1
	if t.Name == "settings_set" {
		use += " [value]"
		maxArgs = 2
	}
	c := &cobra.Command{Use: use, Short: t.Description, Args: cobra.MaximumNArgs(maxArgs), SilenceUsage: true}
	strs, ints, bools := map[string]*string{}, map[string]*int{}, map[string]*bool{}
	ps := props(t)
	for _, p := range ps {
		switch p.typ {
		case "integer":
			ints[p.name] = c.Flags().Int(flagName(p.name), 0, p.desc)
		case "boolean":
			bools[p.name] = c.Flags().Bool(flagName(p.name), false, p.desc)
		default:
			strs[p.name] = c.Flags().String(flagName(p.name), "", p.desc)
		}
	}
	var center, dryRun *bool
	if t.Name == "send" {
		center = c.Flags().BoolP("center", "c", false, "center the message (the same as --align center)")
		dryRun = c.Flags().Bool("dry-run", false, "show the layout without sending (the same as preview)")
		c.Long = t.Description + `

Use "-" to read the message from stdin:
  echo "Hello" | vesta send -`
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		raw := map[string]any{}
		for _, p := range ps {
			if !cmd.Flags().Changed(flagName(p.name)) {
				continue
			}
			switch p.typ {
			case "integer":
				raw[p.name] = *ints[p.name]
			case "boolean":
				raw[p.name] = *bools[p.name]
			default:
				raw[p.name] = *strs[p.name]
			}
		}
		if len(args) == 2 {
			raw["value"] = args[1]
		}
		if len(args) >= 1 {
			if positional == "" {
				return fmt.Errorf("%s takes no argument", t.Name)
			}
			val := args[0]
			if val == "-" && positional == "text" {
				data, err := io.ReadAll(os.Stdin)
				if err != nil {
					return fmt.Errorf("failed to read from stdin: %w", err)
				}
				val = strings.TrimSuffix(string(data), "\n")
			}
			raw[positional] = val
		}
		name := t.Name
		if center != nil && *center {
			raw["align"] = "center"
		}
		if dryRun != nil && *dryRun {
			name = "preview"
			delete(raw, "dwell_minutes")
			delete(raw, "after")
		}
		if text, ok := raw["text"].(string); ok {
			if w := parser.FormatWarnings(parser.Parse(text, cfg.Device).Warnings); w != "" {
				fmt.Fprintln(cmd.ErrOrStderr(), w)
			}
		}
		if name != sdk.PathsTool {
			// paths needs no board, so it answers when one cannot be set up.
			done, err := vesta.Open()
			if err != nil {
				return err
			}
			if done != nil {
				defer done()
			}
		}
		data, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		res, err := vesta.Call(name, data, protocol.CallContext{Origin: protocol.OriginCLI})
		if err != nil {
			return err
		}
		if !res.OK {
			return fmt.Errorf("refused: %s", res.Error)
		}
		if jsonFlag {
			return printResult(cmd, res.Data)
		}
		fmt.Fprintln(cmd.OutOrStdout(), strings.TrimSuffix(strings.ReplaceAll(res.Content, "```\n", ""), "\n```"))
		return nil
	}
	return c
}
