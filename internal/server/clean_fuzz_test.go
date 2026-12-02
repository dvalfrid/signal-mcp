package server

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// FuzzClean checks that whatever another person puts in a name, clean returns
// valid UTF-8 with no control or bidi characters, within the length cap.
// Run longer with: go test ./internal/server -run '^$' -fuzz '^FuzzClean$' -fuzztime 1m
func FuzzClean(f *testing.F) {
	for _, s := range []string{
		"",
		"Alice",
		"  Bob\n",
		"evil" + string(rune(0x202e)) + "txt.exe",
		"a" + string(rune(0x200f)) + "b\x00c\x1b[31m",
		"\xff\xfe broken utf-8",
		strings.Repeat("é", maxNameRune+5),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := clean(s)
		if !utf8.ValidString(got) {
			t.Fatalf("clean(%q) = %q: not valid UTF-8", s, got)
		}
		for _, r := range got {
			if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == utf8.RuneError {
				t.Fatalf("clean(%q) = %q: contains %U", s, got, r)
			}
		}
		if n := utf8.RuneCountInString(got); n > maxNameRune+1 { // +1 for "…"
			t.Fatalf("clean(%q) has %d runes, cap is %d", s, n, maxNameRune)
		}
		if strings.TrimLeftFunc(got, unicode.IsSpace) != got {
			t.Fatalf("clean(%q) = %q: leading space", s, got)
		}
	})
}
