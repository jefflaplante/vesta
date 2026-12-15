package cmd

import (
	"bytes"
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
	// A mistyped mode must not fall through to the cloud.
	t.Setenv("VESTABOARD_API_MODE", "fak")
	if _, err = run(t, "show"); err == nil || !strings.Contains(err.Error(), "invalid API mode") {
		t.Fatalf("a mistyped mode was accepted: %v", err)
	}
}
