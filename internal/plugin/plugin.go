// Package plugin is vesta as a Conduit plugin (protocol 1, Conduit's
// docs/plugins.md). Conduit runs the binary once per request:
//
//	vesta conduit manifest       the tools and views, as JSON
//	vesta conduit call <tool>    a CallRequest on stdin, a CallResult on stdout
//	vesta conduit view <name>    a view as a Conduit surface scene
//
// The tools are the ones the command line has (internal/tools), with the
// same arguments and the same rules. A refusal is a result with ok false
// and exit status 0; a non-zero exit means the protocol itself failed.
package plugin

import (
	"encoding/json"
	"fmt"

	"github.com/jefflaplante/vesta/internal/engine"
	"github.com/jefflaplante/vesta/internal/tools"
)

// ProtocolVersion is the Conduit plugin protocol this package speaks.
const ProtocolVersion = 1

// Manifest describes the plugin to Conduit.
type Manifest struct {
	Protocol    int    `json:"protocol"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Guide       string `json:"guide,omitempty"`
	Tools       []Tool `json:"tools"`
	Views       []View `json:"views,omitempty"`
}

// Tool is one callable operation.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
	// Effect is "read" or "write".
	Effect  string   `json:"effect"`
	Changes []string `json:"changes,omitempty"`
}

// View is a scene the plugin draws for a rich client.
type View struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Title       string `json:"title"`
}

// CallRequest is what Conduit writes on stdin for `call`.
type CallRequest struct {
	Protocol int             `json:"protocol"`
	Tool     string          `json:"tool"`
	Args     json.RawMessage `json:"args"`
	Context  CallContext     `json:"context"`
}

// CallContext says who is calling and from where.
type CallContext struct {
	// Origin is "agent" (a model turn), "tap" (a gesture in a client),
	// "cli" (conduit plugins call) or "timer" (the gateway's timer).
	Origin    string `json:"origin,omitempty"`
	Principal string `json:"principal,omitempty"`
	// Interactive is true for an agent turn a person is in.
	Interactive bool `json:"interactive,omitempty"`
}

// CallResult is what the plugin writes on stdout for `call`.
type CallResult struct {
	OK      bool     `json:"ok"`
	Content string   `json:"content,omitempty"`
	Data    any      `json:"data,omitempty"`
	Error   string   `json:"error,omitempty"`
	Changed []string `json:"changed,omitempty"`
}

// ViewResult is what the plugin writes on stdout for `view`.
type ViewResult struct {
	OK    bool   `json:"ok"`
	Title string `json:"title,omitempty"`
	Root  any    `json:"root,omitempty"`
	// Span is how many columns wide the tile starts on a wide layout.
	Span  int    `json:"span,omitempty"`
	Error string `json:"error,omitempty"`
}

// Plugin answers the three verbs for one engine.
type Plugin struct {
	Engine  *engine.Engine
	Version string
}

// Manifest lists the tools and views.
func (p *Plugin) Manifest() Manifest {
	m := Manifest{
		Protocol:    ProtocolVersion,
		Name:        "vesta",
		Version:     p.Version,
		Description: "The split-flap message board: what it shows, sending and scheduling messages, and the owner's limits on what the assistant may post.",
		Guide:       Guide,
		Views:       views(),
	}
	for _, t := range tools.All() {
		effect := "read"
		if t.Write {
			effect = "write"
		}
		m.Tools = append(m.Tools, Tool{Name: t.Name, Description: t.Desc, InputSchema: t.Schema(), Effect: effect, Changes: t.Changes})
	}
	return m
}

// caller is who a call context stands for. Anything the context does not
// say plainly is the least trusted reading: a model turn nobody is in.
func caller(ctx CallContext) engine.Caller {
	switch ctx.Origin {
	case engine.OriginTap, engine.OriginCLI, engine.OriginTimer:
		return engine.Caller{Origin: ctx.Origin}
	case engine.OriginAgent:
		return engine.Caller{Origin: engine.OriginAgent, Interactive: ctx.Interactive}
	}
	return engine.Caller{Origin: engine.OriginAgent}
}

// Call runs a tool. A returned error is a protocol failure; a refusal or a
// board that could not be reached is a CallResult with OK false.
func (p *Plugin) Call(name string, rawArgs json.RawMessage, ctx CallContext) (*CallResult, error) {
	if _, ok := tools.Find(name); !ok {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	args := map[string]any{}
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return &CallResult{OK: false, Error: "the arguments must be a JSON object"}, nil
		}
	}
	res, err := tools.Call(p.Engine, caller(ctx), name, args)
	out := &CallResult{OK: err == nil}
	if res != nil {
		out.Changed = res.Changed
		if err == nil {
			out.Content, out.Data = res.Content, res.Data
		}
	}
	if err != nil {
		out.Error = err.Error()
	}
	return out, nil
}
