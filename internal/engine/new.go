package engine

import (
	"time"

	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/config"
)

// cloudMinGap is the least time between two sends to the cloud API.
const cloudMinGap = 15 * time.Second

// New makes the engine a config describes: its state directory, zone and
// board. In fake mode the board is a file in the state directory.
func New(cfg *config.Config) (*Engine, error) {
	loc, err := cfg.Location()
	if err != nil {
		return nil, err
	}
	dir := cfg.StateDir()
	board, err := api.NewBoard(cfg, dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{Dir: dir, Device: cfg.Device, Loc: loc, Board: board, Now: time.Now, Sleep: time.Sleep, OwnerName: cfg.OwnerName}
	if cfg.APIMode == config.APIModeCloud {
		e.MinGap = cloudMinGap
	}
	return e, nil
}
