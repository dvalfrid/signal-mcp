package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// statusFile is where the collector says how it is doing, next to the
// archive files. It holds no messages and no personal data.
const statusFile = "collector.json"

// Status is the collector's state, written while it runs, so `signal-mcp
// doctor` can tell a quiet collector from a stopped one.
type Status struct {
	// Updated is when the collector last wrote this, UTC. While it runs it
	// writes at least every few minutes.
	Updated time.Time `json:"updated"`
	// Receiving is whether it is subscribed to the daemon right now.
	Receiving bool `json:"receiving"`
	// Stored counts the lines stored since the collector started.
	Stored int64 `json:"stored"`
	// Stopped is set when the collector exits.
	Stopped bool `json:"stopped,omitempty"`
}

// WriteStatus replaces the status file. A reader never sees half a file: it
// is written beside it and renamed over it.
func WriteStatus(dir string, st Status) error {
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode the collector status: %w", err)
	}
	tmp, err := os.CreateTemp(dir, statusFile+".*")
	if err != nil {
		return fmt.Errorf("write the collector status: %w", err)
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name()) // already failing
		return fmt.Errorf("write the collector status: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, statusFile)); err != nil {
		_ = os.Remove(tmp.Name()) // already failing
		return fmt.Errorf("write the collector status: %w", err)
	}
	return nil
}

// ReadStatus reads the status file. ok is false if the collector has never
// run with this archive.
func ReadStatus(dir string) (st Status, ok bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, statusFile)) //nolint:gosec // G304: the archive folder from config
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, false, nil
	}
	if err != nil {
		return Status{}, false, fmt.Errorf("read the collector status: %w", err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return Status{}, false, fmt.Errorf("read the collector status: %w", err)
	}
	return st, true, nil
}
