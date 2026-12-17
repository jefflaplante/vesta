package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run executes the command line against a fake board in a temporary
// directory. Nothing here can reach a real board: the mode is fake and the
// config file is one that does not exist.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return out.String(), err
}

func TestCommandLine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VESTA_CONFIG", filepath.Join(dir, "none.yaml"))
	t.Setenv("VESTA_DIR", filepath.Join(dir, "state"))
	t.Setenv("VESTABOARD_API_MODE", "fake")
	t.Setenv("VESTABOARD_API_KEY", "")
	t.Setenv("VESTABOARD_LOCAL_API_KEY", "")

	out, err := run(t, "send", "-c", "hello world")
	if err != nil || !strings.Contains(out, "  HELLO WORLD  ") {
		t.Fatalf("send: %v\n%s", err, out)
	}
	board, err := os.ReadFile(filepath.Join(dir, "state", "fake-board.json"))
	if err != nil || !strings.Contains(string(board), `"sends": 1`) {
		t.Fatalf("the fake board was not written: %v %s", err, board)
	}
	if out, err = run(t, "send", "--dry-run", "--center=false", "just looking"); err != nil || !strings.Contains(out, "It fits") {
		t.Fatalf("send --dry-run: %v\n%s", err, out)
	}
	if out, err = run(t, "show"); err != nil || !strings.Contains(out, "HELLO WORLD") || strings.Contains(out, "```") {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if out, err = run(t, "settings_set", "jules.per_hour", "4"); err != nil || !strings.Contains(out, "now 4") {
		t.Fatalf("settings_set: %v\n%s", err, out)
	}
	if out, err = run(t, "schedule_add", "lunch", "--at", "12:00", "--repeat", "weekdays", "--dwell-minutes", "60"); err != nil || !strings.Contains(out, "12:00 weekdays, shows 1 hour") {
		t.Fatalf("schedule_add: %v\n%s", err, out)
	}
	if _, err = run(t, "post", "hello", "--kind", "gossip"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a bad kind was not refused: %v", err)
	}
	// --json on the commands that are not tools.
	jsonOf := func(args ...string) map[string]any {
		t.Helper()
		out, err := run(t, args...)
		var v map[string]any
		if err != nil || json.Unmarshal([]byte(out), &v) != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return v
	}
	if _, err = run(t, "send", "--dry-run=false", "a <3 {red}"); err != nil {
		t.Fatal(err)
	}
	if v := jsonOf("read", "--json"); v["device"] != "note" || len(v["cells"].([]any)) != 3 || v["rows"] != nil {
		t.Errorf("read --json: %v", v)
	}
	if v := jsonOf("read", "--json", "--decode"); v["cells"] != nil || v["text"] != "A <3 {red}" ||
		fmt.Sprint(v["rows"]) != "[A <3 {red}  ]" {
		t.Errorf("read --json --decode: %v", v)
	}
	if out, err = run(t, "read", "--json=false", "--decode=false"); err != nil || !strings.Contains(out, "│") {
		t.Errorf("read: %v\n%s", err, out)
	}
	if v := jsonOf("version", "--json"); v["version"] == nil || v["commit"] == nil {
		t.Errorf("version --json: %v", v)
	}
	t.Setenv("VESTABOARD_LOCAL_API_KEY", "local-secret-1234")
	out, err = run(t, "config", "show", "--json")
	if err != nil || strings.Contains(out, "local-secret") || !strings.Contains(out, `"local_token": "****1234"`) {
		t.Errorf("config show --json: %v\n%s", err, out)
	}
	t.Setenv("VESTABOARD_LOCAL_API_KEY", "")
	if _, err = run(t, "transition", "get", "--json"); err == nil || !strings.Contains(err.Error(), "does not apply") {
		t.Errorf("transition get --json: %v", err)
	}
	if _, err = run(t, "config", "set", "device", "note", "--json"); err == nil || !strings.Contains(err.Error(), "does not apply") {
		t.Errorf("config set --json: %v", err)
	}
	if _, err = run(t, "version", "--json=false"); err != nil {
		t.Fatal(err)
	}

	// A mistyped mode must not fall through to the cloud.
	t.Setenv("VESTABOARD_API_MODE", "fak")
	if _, err = run(t, "show"); err == nil || !strings.Contains(err.Error(), "invalid API mode") {
		t.Fatalf("a mistyped mode was accepted: %v", err)
	}
}

// paths reports the config file and state directory in effect, and still
// answers when the config cannot be used.
func TestPaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("VESTA_CONFIG", filepath.Join(dir, "none.yaml"))
	t.Setenv("VESTA_DIR", filepath.Join(dir, "state"))
	t.Setenv("VESTABOARD_API_MODE", "fake")
	t.Setenv("VESTABOARD_API_KEY", "s3cret-token")
	t.Setenv("VESTABOARD_LOCAL_API_KEY", "")
	t.Setenv("CONDUIT_PLUGIN", "")
	t.Setenv("CONDUIT_PLUGIN_DATA", "")
	t.Setenv("CONDUIT_DATA_DIR", "")

	out, err := run(t, "paths")
	if err != nil {
		t.Fatalf("paths: %v\n%s", err, out)
	}
	for _, want := range []string{"run as: command line", filepath.Join(dir, "none.yaml"), "chosen by: $VESTA_CONFIG",
		filepath.Join(dir, "state"), "chosen by: $VESTA_DIR", "fake, from $VESTABOARD_API_MODE", "set, from $VESTABOARD_API_KEY (value hidden)"} {
		if !strings.Contains(out, want) {
			t.Errorf("paths lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "s3cret-token") {
		t.Errorf("paths shows the token:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "state")); err == nil {
		t.Error("paths created the state directory")
	}

	// A second state directory where the defaults put it is named.
	stray := filepath.Join(dir, ".local", "share", "vesta")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray, "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "paths")
	if err != nil || !strings.Contains(out, "WARNING: A second vesta store exists at "+stray) {
		t.Errorf("the second state directory is not reported: %v\n%s", err, out)
	}

	// A mode that does not load: every other command refuses, paths says why.
	t.Setenv("VESTABOARD_API_MODE", "nonsense")
	if _, err := run(t, "show"); err == nil {
		t.Fatal("show ran with an invalid API mode")
	}
	out, err = run(t, "paths")
	if err != nil || !strings.Contains(out, "The config could not be loaded") {
		t.Errorf("paths with a config that does not load: %v\n%s", err, out)
	}
}
