// Package archive is the local message archive: what the collector receives
// from signal-cli, kept because signal-cli itself keeps no message history
// (docs/design.md §2).
//
// Design decisions:
//
//   - JSON Lines, one file per month (2026-12.jsonl, by the time a line was
//     stored, UTC). Each line is the daemon's notification exactly as it
//     arrived: nothing parses it before it is on disk, so a parsing bug can
//     never lose a message. A fixed parser reads the same lines again.
//   - Every line is synced to disk before Append returns. signal-cli has
//     already acknowledged the message to Signal's server when it reaches us,
//     so this file is the only copy this device gets.
//   - The archive holds the owner's messages. Files are created for the
//     owner only (0600, inside the owner's app data folder); nothing from
//     them is logged.
package archive

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Ext is the extension of an archive file.
const Ext = ".jsonl"

// Writer appends lines to the archive. It is not safe for concurrent use:
// the collector has one receiving connection, and so one writer.
type Writer struct {
	dir   string
	now   func() time.Time
	month string
	f     *os.File
}

// NewWriter returns a writer for the archive in dir, creating the folder.
func NewWriter(dir string) (*Writer, error) {
	if dir == "" {
		return nil, errors.New("no archive folder: set SIGNAL_ARCHIVE_DIR")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the archive folder: %w", err)
	}
	return &Writer{dir: dir, now: time.Now}, nil
}

// Append stores one line, as it is, and syncs it to disk. The line must not
// contain a newline; a trailing carriage return is dropped.
func (w *Writer) Append(line []byte) error {
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(line) == 0 {
		return nil
	}
	if bytes.ContainsAny(line, "\r\n") {
		return errors.New("archive: a line with a line break inside")
	}
	if err := w.open(); err != nil {
		return err
	}
	buf := make([]byte, 0, len(line)+1)
	buf = append(append(buf, line...), '\n')
	if _, err := w.f.Write(buf); err != nil {
		return fmt.Errorf("write to the archive: %w", err)
	}
	if err := w.f.Sync(); err != nil {
		return fmt.Errorf("sync the archive to disk: %w", err)
	}
	return nil
}

// open makes sure the current month's file is open. A file whose last line
// was cut off (a crash mid-write) gets a newline first, so the cut line
// stays one unreadable line and the next one is whole.
func (w *Writer) open() error {
	month := w.now().UTC().Format("2006-01")
	if w.f != nil && month == w.month {
		return nil
	}
	if err := w.Close(); err != nil {
		return err
	}
	p := filepath.Join(w.dir, month+Ext)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600) //nolint:gosec // G304: the path is the archive folder from config plus a month
	if err != nil {
		return fmt.Errorf("open the archive file: %w", err)
	}
	if err := endWithNewline(f); err != nil {
		_ = f.Close() // already failing
		return err
	}
	w.f, w.month = f, month
	return nil
}

func endWithNewline(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat the archive file: %w", err)
	}
	if st.Size() == 0 {
		return nil
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, st.Size()-1); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read the archive file: %w", err)
	}
	if last[0] == '\n' {
		return nil
	}
	if _, err := f.Write([]byte{'\n'}); err != nil {
		return fmt.Errorf("write to the archive: %w", err)
	}
	return nil
}

// Close closes the open file, if any.
func (w *Writer) Close() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f, w.month = nil, ""
	if err != nil {
		return fmt.Errorf("close the archive file: %w", err)
	}
	return nil
}

// LastWrite returns when a message was last stored: the newest archive
// file's modification time, or the zero time if there is none.
func LastWrite(dir string) (time.Time, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read the archive folder: %w", err)
	}
	var last time.Time
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != Ext {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return time.Time{}, fmt.Errorf("read the archive folder: %w", err)
		}
		if info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last, nil
}
