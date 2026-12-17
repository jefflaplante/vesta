package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jefflaplante/vesta/internal/engine"
	"github.com/jefflaplante/vesta/internal/parser"
	"github.com/jefflaplante/vesta/internal/tools"
	"github.com/spf13/cobra"
)

var jsonFlag bool

// Every tool in the table is a command: `vesta hold --on --minutes 60`,
// `vesta schedule_add "LUNCH" --at 12:00 --repeat weekdays`. The plugin
// offers the same tools with the same arguments.
func init() {
	for _, t := range tools.All() {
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

func toolCommand(t tools.Tool) *cobra.Command {
	use := t.Name
	if t.Positional != "" {
		use += " [" + t.Positional + "]"
	}
	maxArgs := 1
	if t.Name == "settings_set" {
		use += " [value]"
		maxArgs = 2
	}
	c := &cobra.Command{Use: use, Short: t.Desc, Args: cobra.MaximumNArgs(maxArgs), SilenceUsage: true}
	strs, ints, bools := map[string]*string{}, map[string]*int{}, map[string]*bool{}
	for _, p := range t.Props {
		desc := p.Desc
		switch p.Type {
		case "integer":
			ints[p.Name] = c.Flags().Int(flagName(p.Name), 0, desc)
		case "boolean":
			bools[p.Name] = c.Flags().Bool(flagName(p.Name), false, desc)
		default:
			strs[p.Name] = c.Flags().String(flagName(p.Name), "", desc)
		}
	}
	var center, dryRun *bool
	if t.Name == "send" {
		center = c.Flags().BoolP("center", "c", false, "center the message (the same as --align center)")
		dryRun = c.Flags().Bool("dry-run", false, "show the layout without sending (the same as preview)")
		c.Long = t.Desc + `

Use "-" to read the message from stdin:
  echo "Hello" | vesta send -`
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		raw := map[string]any{}
		for _, p := range t.Props {
			if !cmd.Flags().Changed(flagName(p.Name)) {
				continue
			}
			switch p.Type {
			case "integer":
				raw[p.Name] = *ints[p.Name]
			case "boolean":
				raw[p.Name] = *bools[p.Name]
			default:
				raw[p.Name] = *strs[p.Name]
			}
		}
		if len(args) == 2 {
			raw["value"] = args[1]
		}
		if len(args) >= 1 {
			if t.Positional == "" {
				return fmt.Errorf("%s takes no argument", t.Name)
			}
			val := args[0]
			if val == "-" && t.Positional == "text" {
				data, err := io.ReadAll(os.Stdin)
				if err != nil {
					return fmt.Errorf("failed to read from stdin: %w", err)
				}
				val = strings.TrimSuffix(string(data), "\n")
			}
			raw[t.Positional] = val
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
		var e *engine.Engine
		if name != "paths" {
			// paths needs no board, so it answers when one cannot be set up.
			var err error
			if e, err = engine.New(cfg); err != nil {
				return err
			}
		}
		res, err := tools.Call(e, engine.Caller{Origin: engine.OriginCLI}, name, raw)
		if res != nil && err == nil {
			if jsonFlag {
				if err := printResult(cmd, res.Data); err != nil {
					return err
				}
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), strings.TrimSuffix(strings.ReplaceAll(res.Content, "```\n", ""), "\n```"))
			}
		}
		if engine.IsRefusal(err) {
			return fmt.Errorf("refused: %w", err)
		}
		return err
	}
	return c
}
