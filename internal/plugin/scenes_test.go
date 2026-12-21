package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	sdk "github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/plugintest"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/aegis-plugin-sdk/scene"
	"github.com/jefflaplante/vesta/internal/engine"
)

// vesta has no sheet views, so there is nothing for plugintest.Draw to
// draw with arguments.
func TestNoSheets(t *testing.T) {
	for _, v := range newRig(t).p.Views {
		if v.Sheet {
			t.Errorf("view %s is a sheet: draw it with plugintest.Draw", v.Name)
		}
	}
}

func TestScenesEmptyAndFilled(t *testing.T) {
	r := newRig(t)
	plugintest.CheckPlugin(t, r.p)
	stock(r)
	plugintest.CheckPlugin(t, r.p)
	// The quiet hours button gives both times in one argument,
	// "{{form.from}}-{{form.to}}"; scene.Check accepts that since SDK v0.1.1,
	// as the gateway does, so the jules tile has no problems.
	m := r.p.Manifest()
	jules, err := r.p.View(protocol.ViewRequest{View: engine.ViewJules, Supports: sdk.AllCapabilities})
	if err != nil {
		t.Fatal(err)
	}
	problems := scene.Check(jules.Root, &m)
	if len(problems) != 0 {
		t.Errorf("scene.Check on jules: %v", problems)
	}
}

// stock gives the board a little of everything, as the owner and the
// assistant would, with invented messages.
func stock(r *rig) {
	r.t.Helper()
	r.ok(tap, "send", `{"text":"dinner at 7"}`)
	r.ok(tap, "schedule_add", `{"text":"lunch","at":"12:00","repeat":"weekdays"}`)
	r.ok(tap, "schedule_add", `{"text":"lights out","at":"22:30","repeat":"daily","dwell_minutes":60}`)
	r.ok(tap, "saved_add", `{"text":"back soon","align":"center"}`)
	r.refused(unasked, "post", `{"text":"water plants","kind":"nudge"}`, "nudge")
	r.ok(tap, "hold", `{"on":true,"minutes":30}`)
	r.ok(unasked, "post", `{"text":"rain at 4","kind":"alert"}`)
	r.ok(live, "draft_set", `{"text":"taco night","align":"center"}`)
}

var quotedID = regexp.MustCompile(`"[0-9a-f]{8}"`)

// fixIDs replaces the random ids in the state files with fixed ones, in
// the order they first appear, so a scene drawn from them is the same on
// every run.
func fixIDs(t *testing.T, dir string) {
	t.Helper()
	ids := map[string]string{}
	for _, name := range []string{engine.StateFile, engine.ScheduleFile, engine.SavedFile, engine.HistoryFile} {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data = quotedID.ReplaceAllFunc(data, func(id []byte) []byte {
			if ids[string(id)] == "" {
				ids[string(id)] = fmt.Sprintf(`"0000%04d"`, len(ids)+1)
			}
			return []byte(ids[string(id)])
		})
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The tiles as the owner sees them, from fixed state at a fixed time.
// UPDATE_GOLDEN=1 writes testdata/*.golden.json.
func TestGoldenTiles(t *testing.T) {
	r := newRig(t)
	stock(r)
	fixIDs(t, r.e.Dir)
	for _, v := range r.p.Views {
		rich := drawView(t, r.p, v.Name, plugintest.Gateways["rich"]...)
		plugintest.Golden(t, v.Name, rich)
		// vesta draws nothing a gateway from before the rich additions
		// would refuse, so such a gateway gets the same scene.
		a, _ := json.Marshal(rich)
		b, _ := json.Marshal(drawView(t, r.p, v.Name))
		if string(a) != string(b) {
			t.Errorf("%s: a legacy gateway gets another scene", v.Name)
		}
	}
	if got := strings.TrimSpace(texts(r.scene(engine.ViewBoard))); !strings.Contains(got, "DINNER AT 7") {
		t.Errorf("board: %s", got)
	}
}

// drawView is plugintest.Draw, except for jules (see checkPlugin).
func drawView(t *testing.T, p *sdk.Plugin, view string, supports ...string) *protocol.ViewResult {
	t.Helper()
	if view != engine.ViewJules {
		return plugintest.Draw(t, p, view, nil, supports...)
	}
	res, err := p.View(protocol.ViewRequest{Protocol: protocol.Version, View: view, Supports: supports})
	if err != nil || !res.OK {
		t.Fatalf("view %s: %+v %v", view, res, err)
	}
	return res
}
