package signalcli

import (
	"bytes"
	"errors"
	"testing"
)

// FuzzReadResponse feeds arbitrary daemon output to readResponse: it must
// return (an answer or an error) without panicking, and never accept an
// answer to another request id.
// Run longer with: go test ./internal/signalcli -run '^$' -fuzz '^FuzzReadResponse$' -fuzztime 1m
func FuzzReadResponse(f *testing.F) {
	for _, s := range []string{
		``,
		`{"jsonrpc":"2.0","id":7,"result":{"version":"0.14.10"}}` + "\n",
		`{"jsonrpc":"2.0","method":"receive","params":{}}` + "\n" + `{"jsonrpc":"2.0","id":7,"result":[]}` + "\n",
		`{"jsonrpc":"2.0","id":7,"error":{"code":-5,"message":"rate limit"}}` + "\n",
		`{"jsonrpc":"2.0","id":8,"result":[]}` + "\n",
		`{"jsonrpc":"2.0","id":7,"result":"not an object"}` + "\n",
		`{"id":7,"result":[{"number":"+46700000001","profile":null}]}`,
		"not json\n",
		`{"id":null}` + "\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		const id = 7
		var contacts []Contact
		err := readResponse(bytes.NewReader(data), id, "listContacts", &contacts)
		if err == nil && !bytes.Contains(data, []byte("7")) {
			t.Fatalf("accepted an answer without id %d: %q", id, data)
		}
		var v struct {
			Version string `json:"version"`
		}
		_ = readResponse(bytes.NewReader(data), id, "version", &v)
		if err := readResponse(bytes.NewReader(nil), id, "version", nil); !errors.Is(err, errNoAnswer) {
			t.Fatalf("empty input: got %v, want errNoAnswer", err)
		}
	})
}
