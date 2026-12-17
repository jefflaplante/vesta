package plugin

import (
	"os"
	"path/filepath"

	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/config"
	"github.com/jefflaplante/vesta/internal/engine"
)

// PathsInput is what the paths report is about. It needs no engine, so
// the report also answers when the board cannot be set up.
//
// vesta keeps its config in a file ($VESTA_CONFIG) and its state in a
// directory chosen by $VESTA_DIR, then the config file's `dir`, then the
// default: three steps, which the SDK's datadir.Spec (a flag, the
// tool's variable, the default) does not have. So the report is built
// here, on the SDK's pathsreport.
type PathsInput struct {
	Config  *config.Config
	Version string
	// LoadError is why the config could not be loaded, when it could not.
	LoadError error
	// LocalFlag says --local was given.
	LocalFlag bool
}

func setOrNot(from string) string {
	if from == "" {
		return "not set"
	}
	return "set, from " + from + " (value hidden)"
}

// PathsReport says which config file and state directory a run uses and
// what chose them. It opens and creates nothing, and shows no token.
func PathsReport(in PathsInput) *pathsreport.Report {
	cfg := in.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	r := pathsreport.New("vesta", in.Version)

	file, fileSource := config.File()
	cf := r.Add("config file", file, fileSource)
	if !cf.Exists {
		cf.Note = "so only environment variables and defaults apply"
	}
	if in.LoadError != nil {
		r.Warn("The config could not be loaded: %v. The paths below are what the environment and the defaults give.", in.LoadError)
	}
	dir, dirSource := cfg.StateDirSource()
	r.Add("state directory", dir, dirSource)
	for _, f := range []struct{ name, file string }{
		{"board state", engine.StateFile}, {"schedule", engine.ScheduleFile},
		{"saved messages", engine.SavedFile}, {"history", engine.HistoryFile},
	} {
		r.Add(f.name, filepath.Join(dir, f.file), "")
	}
	if cfg.IsFakeMode() {
		r.Add("fake board", filepath.Join(dir, api.FakeBoardFile), "api_mode fake")
	}

	mode, modeFrom := cfg.APIMode, cfg.APIModeFrom
	if in.LocalFlag {
		mode, modeFrom = config.APIModeLocal, "--local"
	}
	if mode == "" {
		mode = "unknown"
	}
	r.None("API mode", mode+", from "+modeFrom)
	r.None("cloud token", setOrNot(cfg.TokenFrom))
	r.None("local token", setOrNot(cfg.LocalTokenFrom))
	if cfg.LocalURL != "" {
		r.None("local URL", cfg.LocalURL+", from "+cfg.LocalURLFrom)
	} else {
		r.None("local URL", "not set")
	}

	r.AddEnv("VESTA_CONFIG", "VESTA_DIR", "VESTABOARD_API_MODE", "VESTABOARD_LOCAL_URL", "CONDUIT_PLUGIN_DATA", "CONDUIT_DATA_DIR")
	r.Note("vesta does not read $CONDUIT_PLUGIN_DATA: the Conduit plugin uses the VESTA_CONFIG and VESTA_DIR in its config entry's env, else the defaults of the user the gateway runs as. `conduit plugins call vesta paths` shows the plugin's own answer.")
	r.Note("$VESTABOARD_API_KEY and $VESTABOARD_LOCAL_API_KEY are read once at start and then cleared from the process, so they are reported above as the tokens' source and not under Environment.")

	cands := []pathsreport.Candidate{{Path: config.DefaultStateDir(), Why: "default location"}}
	if d := os.Getenv("VESTA_DIR"); d != "" {
		cands = append(cands, pathsreport.Candidate{Path: d, Why: "$VESTA_DIR"})
	}
	if cfg.Dir != "" {
		cands = append(cands, pathsreport.Candidate{Path: cfg.Dir, Why: "`dir` in the config file"})
	}
	cands = append(cands, pathsreport.ConduitCandidates("vesta")...)
	r.AddOthers(dir, cands, []string{engine.StateFile, engine.ScheduleFile, engine.HistoryFile}, func(p string) string {
		return "set VESTA_DIR=" + p
	})
	return r
}
