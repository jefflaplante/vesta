// Package tools is the one table of what vesta can do. The command line
// (`vesta <tool>`) and the Conduit plugin (`vesta conduit call <tool>`) are
// both made from it, so a tool has the same arguments and the same rules
// wherever it is called from.
package tools

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jefflaplante/vesta/internal/engine"
)

// Prop is one argument of a tool.
type Prop struct {
	Name string
	// Type is "string", "integer", "boolean" or "scalar" (a string, number
	// or boolean, read as text).
	Type string
	Desc string
	Enum []string
}

// Tool is one operation.
type Tool struct {
	Name string
	Desc string
	// Write is false for a tool that only reads.
	Write bool
	// Changes names the views a successful call may change.
	Changes  []string
	Props    []Prop
	Required []string
	// Positional names the argument the command line takes without a flag.
	Positional string
	Run        func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error)
}

// Args are a call's checked arguments.
type Args map[string]any

// Str returns a string argument, or "".
func (a Args) Str(name string) string {
	s, _ := a[name].(string)
	return s
}

// StrPtr returns a string argument, or nil when it was not given.
func (a Args) StrPtr(name string) *string {
	if s, ok := a[name].(string); ok {
		return &s
	}
	return nil
}

// IntPtr returns an integer argument, or nil when it was not given.
func (a Args) IntPtr(name string) *int {
	if n, ok := a[name].(int); ok {
		return &n
	}
	return nil
}

// Int returns an integer argument, or 0.
func (a Args) Int(name string) int {
	n, _ := a[name].(int)
	return n
}

// BoolPtr returns a boolean argument, or nil when it was not given.
func (a Args) BoolPtr(name string) *bool {
	if b, ok := a[name].(bool); ok {
		return &b
	}
	return nil
}

// Check turns raw JSON arguments into Args. A field the tool does not
// have, a missing required field or a value of the wrong type is refused,
// so a model's typo is reported instead of dropped.
func (t Tool) Check(raw map[string]any) (Args, error) {
	out := Args{}
	known := map[string]Prop{}
	for _, p := range t.Props {
		known[p.Name] = p
	}
	names := make([]string, 0, len(raw))
	for k := range raw {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := raw[k]
		p, ok := known[k]
		if !ok {
			return nil, &engine.Refusal{Reason: fmt.Sprintf("%s has no argument %q; it takes %s", t.Name, k, t.argNames())}
		}
		if v == nil {
			continue
		}
		switch p.Type {
		case "string":
			s, ok := v.(string)
			if !ok {
				return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be text", k)}
			}
			if len(p.Enum) > 0 && !contains(p.Enum, s) {
				return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be one of %s", k, strings.Join(p.Enum, ", "))}
			}
			out[k] = s
		case "integer":
			switch n := v.(type) {
			case float64:
				if n != math.Trunc(n) || math.Abs(n) > 1e9 {
					return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be a whole number", k)}
				}
				out[k] = int(n)
			case int:
				out[k] = n
			case string:
				// A form or template value arrives as text.
				var i int
				if _, err := fmt.Sscanf(n, "%d", &i); err != nil || fmt.Sprint(i) != strings.TrimSpace(n) {
					return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be a whole number", k)}
				}
				out[k] = i
			default:
				return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be a whole number", k)}
			}
		case "boolean":
			switch b := v.(type) {
			case bool:
				out[k] = b
			case string:
				switch strings.ToLower(b) {
				case "true", "on", "yes":
					out[k] = true
				case "false", "off", "no":
					out[k] = false
				default:
					return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be true or false", k)}
				}
			default:
				return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be true or false", k)}
			}
		case "scalar":
			switch x := v.(type) {
			case string:
				out[k] = x
			case bool:
				out[k] = fmt.Sprint(x)
			case float64:
				if x == math.Trunc(x) {
					out[k] = fmt.Sprintf("%d", int64(x))
				} else {
					out[k] = fmt.Sprint(x)
				}
			case int:
				out[k] = fmt.Sprint(x)
			default:
				return nil, &engine.Refusal{Reason: fmt.Sprintf("%s must be text, a number or true/false", k)}
			}
		}
	}
	for _, r := range t.Required {
		if _, ok := out[r]; !ok {
			return nil, &engine.Refusal{Reason: fmt.Sprintf("%s needs %s", t.Name, r)}
		}
	}
	return out, nil
}

func (t Tool) argNames() string {
	if len(t.Props) == 0 {
		return "no arguments"
	}
	names := make([]string, len(t.Props))
	for i, p := range t.Props {
		names[i] = p.Name
	}
	return strings.Join(names, ", ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Schema is the tool's arguments as a JSON Schema.
func (t Tool) Schema() map[string]any {
	props := map[string]any{}
	for _, p := range t.Props {
		s := map[string]any{"description": p.Desc}
		if p.Type == "scalar" {
			s["type"] = []string{"string", "boolean", "number"}
		} else {
			s["type"] = p.Type
		}
		if len(p.Enum) > 0 {
			s["enum"] = p.Enum
		}
		props[p.Name] = s
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(t.Required) > 0 {
		schema["required"] = t.Required
	}
	return schema
}

// Find returns the tool with a name.
func Find(name string) (Tool, bool) {
	for _, t := range All() {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Call checks the arguments and runs a tool.
func Call(e *engine.Engine, c engine.Caller, name string, raw map[string]any) (*engine.Result, error) {
	t, ok := Find(name)
	if !ok {
		return nil, &engine.Refusal{Reason: fmt.Sprintf("there is no tool %q", name)}
	}
	if c.Origin == engine.OriginTimer && name != "tick" {
		return nil, &engine.Refusal{Reason: "the timer may only run tick"}
	}
	args, err := t.Check(raw)
	if err != nil {
		return nil, err
	}
	return t.Run(e, c, args)
}
