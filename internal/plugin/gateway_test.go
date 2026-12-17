package plugin

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/plugintest"
	"github.com/jefflaplante/vesta/internal/engine"
)

// The vesta executable run as a gateway runs it, against a fake board in a
// temporary home: nothing here reads the owner's config or reaches a board.
func TestThroughAGateway(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the executable")
	}
	bin := plugintest.Build(t, "../..")
	home := t.TempDir()
	env := func(mode string) map[string]string {
		return map[string]string{
			"HOME":                home,
			"VESTA_CONFIG":        filepath.Join(home, "none.yaml"),
			"VESTA_DIR":           filepath.Join(home, "state"),
			"VESTABOARD_API_MODE": mode,
			"TZ":                  "UTC",
		}
	}
	g := &plugintest.Gateway{Path: bin, Name: "vesta", Env: env("fake")}

	m, err := g.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "vesta" || len(m.Tools) != 20 || len(m.Views) != 5 {
		t.Fatalf("manifest: %s, %d tools, %d views", m.Name, len(m.Tools), len(m.Views))
	}

	// The owner turns quiet hours off, so that the run does not depend on
	// the time of day; the assistant posts in a turn nobody is in.
	res, err := g.Tap("settings_set", map[string]any{"key": "quiet", "value": "off"})
	if err != nil || !res.OK {
		t.Fatalf("tap settings_set: %+v %v", res, err)
	}
	res, err = g.Agent("post", map[string]any{"text": "rain at 4", "kind": "alert"}, false)
	if err != nil || !res.OK || !strings.Contains(res.Content, "RAIN AT 4") {
		t.Fatalf("agent post: %+v %v", res, err)
	}
	// A tap holds the board.
	res, err = g.Tap("hold", map[string]any{"on": true, "minutes": 30})
	if err != nil || !res.OK || !strings.Contains(res.Content, "Held until") {
		t.Fatalf("tap hold: %+v %v", res, err)
	}
	// What only the owner may do is refused, with exit status 0.
	res, err = g.Agent("clear", map[string]any{}, false)
	if err != nil || res.OK || !strings.Contains(res.Error, "owner's") {
		t.Fatalf("agent clear: %+v %v", res, err)
	}
	res, err = g.Tap("send", map[string]any{"text": "hi", "colour": "red"})
	if err != nil || res.OK || !strings.Contains(res.Error, `unknown argument "colour"`) {
		t.Fatalf("an unknown argument: %+v %v", res, err)
	}
	res, err = g.Agent("paths", map[string]any{}, false)
	if err != nil || !res.OK || !strings.Contains(res.Content, filepath.Join(home, "state")) || !strings.Contains(res.Content, "run as: conduit plugin") {
		t.Fatalf("paths: %+v %v", res, err)
	}

	// The board for a current gateway and for one from before the rich
	// scene additions.
	for _, legacy := range []bool{false, true} {
		v := &plugintest.Gateway{Path: bin, Name: "vesta", Env: env("fake"), Legacy: legacy}
		view, err := v.View(engine.ViewBoard, nil)
		if err != nil || !view.OK || view.Title != "On the board" {
			t.Fatalf("board (legacy %v): %+v %v", legacy, view, err)
		}
		root, _ := view.Root.(map[string]any)
		if !strings.Contains(texts(root), "RAIN AT 4") || !strings.Contains(texts(root), "Jules · Alerts") {
			t.Errorf("board (legacy %v) does not show the alert: %s", legacy, texts(root))
		}
	}

	// A board that is not set up: the gateway does not load the plugin.
	cloud := &plugintest.Gateway{Path: bin, Name: "vesta", Env: env("")}
	if _, err := cloud.Manifest(); err == nil || !strings.Contains(err.Error(), "exited with status 1") {
		t.Fatalf("a manifest with no token: %v", err)
	}
}
