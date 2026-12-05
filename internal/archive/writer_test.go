package archive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAppendStoresLinesAsTheyAre(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "archive")
	w, err := NewWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }
	for _, l := range []string{`{"a":1}`, `{"b":"x"}` + "\r", "", `not json at all`} {
		if err := w.Append([]byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, filepath.Join(dir, "2026-12.jsonl"))
	if want := "{\"a\":1}\n{\"b\":\"x\"}\nnot json at all\n"; got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
	last, err := LastWrite(dir)
	if err != nil || last.IsZero() {
		t.Fatalf("LastWrite = %v, %v", last, err)
	}
}

func TestAppendNewFileEachMonth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w, err := NewWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	if err := w.Append([]byte("one")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := w.Append([]byte("two")); err != nil {
		t.Fatal(err)
	}
	_ = w.Close() // test
	if readFile(t, filepath.Join(dir, "2026-12.jsonl")) != "one\n" || readFile(t, filepath.Join(dir, "2027-01.jsonl")) != "two\n" {
		t.Fatal("lines did not go to their month's file")
	}
}

// A line cut off by a crash stays a line of its own: the next message is
// not glued to it.
func TestAppendAfterCutLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "2026-12.jsonl")
	if err := os.WriteFile(p, []byte("{\"whole\":1}\n{\"cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := NewWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }
	if err := w.Append([]byte(`{"next":2}`)); err != nil {
		t.Fatal(err)
	}
	_ = w.Close() // test
	if got, want := readFile(t, p), "{\"whole\":1}\n{\"cut\n{\"next\":2}\n"; got != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestAppendRefusesEmbeddedNewline(t *testing.T) {
	t.Parallel()
	w, err := NewWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }() // test
	if err := w.Append([]byte("a\nb")); err == nil {
		t.Fatal("a line with a newline inside was accepted")
	}
}

func TestLastWriteNoArchive(t *testing.T) {
	t.Parallel()
	last, err := LastWrite(filepath.Join(t.TempDir(), "missing"))
	if err != nil || !last.IsZero() {
		t.Fatalf("LastWrite = %v, %v", last, err)
	}
}

func TestNewWriterNeedsAFolder(t *testing.T) {
	t.Parallel()
	if _, err := NewWriter(""); err == nil {
		t.Fatal("NewWriter(\"\") succeeded")
	}
}
