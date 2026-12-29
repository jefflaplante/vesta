// Package plugin is vesta's tools and views, described for the Conduit
// plugin SDK. The SDK serves them to a gateway (`vesta conduit manifest`,
// `call <tool>`, `view <name>`); the command line makes a command of each
// tool from the same description, so a tool has the same arguments and
// the same rules wherever it is called from.
//
// What vesta decides here is the board's: who may change it, what a tool
// says, what a view draws. The protocol, the origin rules, strict
// arguments and the rewrite of a scene for an older gateway are the SDK's.
package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"

	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	sdk "github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/vesta/internal/engine"
)

// Description is the plugin's line in the manifest.
const Description = "The split-flap message board: what it shows, sending and scheduling messages, and the owner's limits on what the assistant may post."

// Options are what the plugin needs from the program that serves it.
type Options struct {
	Version string
	// Engine makes the engine for the board the config names. It fails
	// when the board is not configured, which fails the manifest, so the
	// gateway does not offer tools that cannot work. It must create
	// nothing.
	Engine func() (*engine.Engine, error)
	// Paths is the `paths` report. It needs no engine, so it answers when
	// the board cannot be set up.
	Paths func() *pathsreport.Report
}

// vesta is the plugin's state for one run: the engine Open made.
type vesta struct {
	e *engine.Engine
}

// New describes vesta as a plugin.
func New(o Options) *sdk.Plugin {
	v := &vesta{}
	return &sdk.Plugin{
		Name:        "vesta",
		Version:     o.Version,
		Description: Description,
		Guide:       Guide,
		// vesta has always read an agent turn without the interactive mark
		// as one nobody is in: the gateway it runs under marks the turns a
		// person is in.
		TurnsMarked: true,
		Tools:       v.tools(),
		Views:       v.views(),
		Check: func() error {
			_, err := o.Engine()
			return err
		},
		Open: func() (func(), error) {
			e, err := o.Engine()
			if err != nil {
				return nil, err
			}
			v.e = e
			return nil, nil
		},
		Refused: refused,
		Paths:   o.Paths,
	}
}

// caller is who a call stands for, as the engine's rules read it.
//
// A device has always been read as the assistant in a turn nobody is in:
// its sends are the assistant's alerts and the owner's own tools are not
// offered to it. The SDK reads a device as the owner's hand, so it is
// mapped here to keep vesta's rules as they were.
func caller(c *sdk.Call) engine.Caller {
	if c.Context.Member() != "" {
		return engine.Caller{Origin: c.Origin(), Interactive: c.Attended(), Member: c.Context.Principal}
	}
	if c.Origin() == protocol.OriginDevice {
		return engine.Caller{Origin: engine.OriginAgent}
	}
	return engine.Caller{Origin: c.Origin(), Interactive: c.Attended()}
}

// refused says whether an error is the caller's to hear about: a rule
// that turned the call down (engine.Refusal, the SDK's own refusals are
// found without this hook) or a send the board did not take. Anything
// else (a state file that cannot be read or written, a bad time zone) is
// a fault of this machine and a protocol failure.
func refused(err error) (string, bool) {
	var r *engine.Refusal
	if errors.As(err, &r) {
		return r.Reason, true
	}
	var b *engine.BoardError
	if errors.As(err, &b) {
		return b.Error(), true
	}
	return "", false
}

// op is one of the engine's operations with its checked arguments.
type op func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error)

// run makes a handler of an operation: decode, check, run, answer.
func (v *vesta) run(fn op) sdk.Handler {
	return func(c *sdk.Call) (*sdk.Result, error) {
		a, err := decode(c)
		if err != nil {
			return nil, err
		}
		who := caller(c)
		res, err := fn(v.e.For(who), who, a)
		if err != nil {
			reason, ok := refused(err)
			if !ok {
				return nil, err
			}
			// A refusal keeps what it changed: a refused post is a line of
			// the history, which the tiles redraw.
			out := sdk.Failf("%s", reason)
			if res != nil {
				out.Changed = res.Changed
			}
			return out, nil
		}
		changed := res.Changed
		if changed == nil {
			// The engine says what changed; nothing is nothing, not every
			// view the tool declares.
			changed = []string{}
		}
		return &sdk.Result{OK: true, Content: res.Content, Data: res.Data, Changed: changed}, nil
	}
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

// decode reads a call's arguments: strictly, by Call.Decode, so an
// argument the tool does not have is refused, then each against the tool's
// schema. A form or a template gives numbers and switches as text, so an
// integer or a boolean is also taken from its text, and a scalar (a
// setting's value) is read as text whatever it was.
func decode(c *sdk.Call) (Args, error) {
	if raw := bytes.TrimSpace(c.Args); len(raw) > 0 && raw[0] != '{' && string(raw) != "null" {
		return nil, sdk.Refuse("the arguments must be a JSON object")
	}
	props, _ := c.Tool.Input["properties"].(map[string]any)
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	sort.Strings(names)

	// A struct with one field per argument, for the strict decoding.
	fields := make([]reflect.StructField, len(names))
	for i, n := range names {
		fields[i] = reflect.StructField{Name: fmt.Sprintf("A%d", i), Type: reflect.TypeOf((*any)(nil)).Elem(),
			Tag: reflect.StructTag(`json:"` + n + `"`)}
	}
	in := reflect.New(reflect.StructOf(fields))
	if err := c.Decode(in.Interface()); err != nil {
		return nil, err
	}

	out := Args{}
	for i, k := range names {
		v := in.Elem().Field(i).Interface()
		if v == nil {
			continue
		}
		p, _ := props[k].(map[string]any)
		switch p["type"] {
		case "string":
			s, ok := v.(string)
			if !ok {
				return nil, sdk.Refuse("%s must be text", k)
			}
			if enum, _ := p["enum"].([]string); len(enum) > 0 && !contains(enum, s) {
				return nil, sdk.Refuse("%s must be one of %s", k, strings.Join(enum, ", "))
			}
			out[k] = s
		case "integer":
			switch n := v.(type) {
			case float64:
				if n != math.Trunc(n) || math.Abs(n) > 1e9 {
					return nil, sdk.Refuse("%s must be a whole number", k)
				}
				out[k] = int(n)
			case string:
				var i int
				if _, err := fmt.Sscanf(n, "%d", &i); err != nil || fmt.Sprint(i) != strings.TrimSpace(n) {
					return nil, sdk.Refuse("%s must be a whole number", k)
				}
				out[k] = i
			default:
				return nil, sdk.Refuse("%s must be a whole number", k)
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
					return nil, sdk.Refuse("%s must be true or false", k)
				}
			default:
				return nil, sdk.Refuse("%s must be true or false", k)
			}
		default: // a scalar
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
			default:
				return nil, sdk.Refuse("%s must be text, a number or true/false", k)
			}
		}
	}
	required, _ := c.Tool.Input["required"].([]string)
	for _, r := range required {
		if _, ok := out[r]; !ok {
			return nil, sdk.Refuse("%s needs %s", c.Tool.Name, r)
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
