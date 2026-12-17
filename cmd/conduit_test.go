package cmd

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
)

func runIn(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	rootCmd.SetIn(strings.NewReader(stdin))
	defer rootCmd.SetIn(nil)
	return run(t, args...)
}

// The three verbs as Conduit runs them: one JSON document on stdout, a
// refusal with exit status 0, a protocol failure with an error.
func TestConduitVerbs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VESTA_CONFIG", filepath.Join(dir, "none.yaml"))
	t.Setenv("VESTA_DIR", filepath.Join(dir, "state"))
	t.Setenv("VESTABOARD_API_MODE", "fake")
	t.Setenv("VESTABOARD_API_KEY", "")
	t.Setenv("VESTABOARD_LOCAL_API_KEY", "")

	out, err := run(t, "conduit", "manifest")
	var m protocol.Manifest
	if err != nil || json.Unmarshal([]byte(out), &m) != nil || m.Name != "vesta" || len(m.Tools) != 20 || len(m.Views) != 5 {
		t.Fatalf("manifest: %v\n%s", err, out)
	}

	call := func(tool, req string) protocol.CallResult {
		t.Helper()
		out, err := runIn(t, req, "conduit", "call", tool)
		var res protocol.CallResult
		if err != nil || json.Unmarshal([]byte(out), &res) != nil {
			t.Fatalf("call %s: %v\n%s", tool, err, out)
		}
		return res
	}
	if res := call("send", `{"protocol":1,"tool":"send","args":{"text":"hello"},"context":{"origin":"tap","principal":"owner"}}`); !res.OK || len(res.Changed) == 0 {
		t.Fatalf("send: %+v", res)
	}
	// No context at all is the command line.
	if res := call("clear", `{"protocol":1,"args":{}}`); !res.OK {
		t.Fatalf("clear with no context: %+v", res)
	}
	if res := call("clear", `{"protocol":1,"args":{},"context":{"origin":"agent"}}`); res.OK || !strings.Contains(res.Error, "owner") {
		t.Fatalf("clear in an unattended turn: %+v", res)
	}
	if res := call("show", `{"protocol":1,"args":{},"context":{"origin":"owner"}}`); res.OK || !strings.Contains(res.Error, "unknown origin") {
		t.Fatalf("show from an unknown origin: %+v", res)
	}
	if res := call("nope", `{"protocol":1,"args":{}}`); res.OK || !strings.Contains(res.Error, "no tool") {
		t.Fatalf("an unknown tool: %+v", res)
	}
	if res := call("clear", `{"protocol":1,"args":{},"context":{"origin":"agent","interactive":true}}`); !res.OK {
		t.Fatalf("clear in a live turn: %+v", res)
	}
	if res := call("show", ``); !res.OK || !strings.Contains(res.Content, "blank") {
		t.Fatalf("show with an empty request: %+v", res)
	}

	for _, bad := range [][2]string{
		{"send", `{"protocol":2,"args":{"text":"x"}}`},
		{"send", `{"protocol":1,"tool":"clear","args":{}}`},
		{"send", `not json`},
	} {
		if out, err := runIn(t, bad[1], "conduit", "call", bad[0]); err == nil {
			t.Errorf("call %s %s: want a protocol failure, got %s", bad[0], bad[1], out)
		}
	}

	out, err = run(t, "conduit", "view", "board")
	var v protocol.ViewResult
	if err != nil || json.Unmarshal([]byte(out), &v) != nil || !v.OK || v.Title != "On the board" || v.Root == nil {
		t.Fatalf("view: %v\n%s", err, out)
	}
	if out, err = run(t, "conduit", "view", "nope"); err != nil || !strings.Contains(out, `"ok":false`) {
		t.Errorf("an unknown view: %v %s", err, out)
	}
}
