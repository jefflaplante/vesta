package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jefflaplante/vesta/internal/config"
)

// Board is something that shows cells: the cloud API, the board's local
// API, or the fake.
type Board interface {
	Send(cells [][]int) error
	Read() ([][]int, error)
}

// NewBoard returns the board the config names. In fake mode it is a JSON
// file in dir and no network is ever touched.
func NewBoard(cfg *config.Config, dir string) (Board, error) {
	if cfg.IsFakeMode() {
		return &FakeBoard{Path: filepath.Join(dir, FakeBoardFile), Device: cfg.Device}, nil
	}
	c, err := NewClientFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	c.httpClient.Timeout = 12 * time.Second
	return c, nil
}

// FakeBoardFile is the fake board's file name in the state directory.
const FakeBoardFile = "fake-board.json"

// FakeBoard is a board kept in a JSON file. Editing the file by hand is
// "someone changed the board elsewhere".
type FakeBoard struct {
	Path   string
	Device string
}

type fakeBoardFile struct {
	Cells  [][]int   `json:"cells"`
	SentAt time.Time `json:"sent_at"`
	Sends  int       `json:"sends"`
}

func (f *FakeBoard) load() (fakeBoardFile, error) {
	var doc fakeBoardFile
	data, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, fmt.Errorf("fake board %s: %w", f.Path, err)
	}
	return doc, nil
}

// Send writes the cells to the file.
func (f *FakeBoard) Send(cells [][]int) error {
	if !ValidCells(cells, f.Device) {
		return fmt.Errorf("fake board: cells are not a %s board", f.Device)
	}
	doc, err := f.load()
	if err != nil {
		return err
	}
	doc.Cells, doc.SentAt, doc.Sends = cells, time.Now().UTC(), doc.Sends+1
	data, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.Path)
}

// Read returns the cells in the file, or a blank board when there is none.
func (f *FakeBoard) Read() ([][]int, error) {
	doc, err := f.load()
	if err != nil {
		return nil, err
	}
	if len(doc.Cells) == 0 {
		return BlankCells(f.Device), nil
	}
	return doc.Cells, nil
}

// Sends returns how many times the fake board was written.
func (f *FakeBoard) Sends() int {
	doc, _ := f.load()
	return doc.Sends
}

// IsAlreadyShown reports whether a send failed only because the board
// already shows these cells.
func IsAlreadyShown(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Type == "FingerprintMatch"
}
