package server

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var update = flag.Bool("update", false, "rewrite testdata/tools.golden.json")

func connect(t *testing.T, st Status) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := New(st).Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() }) // closing an in-memory session cannot fail meaningfully

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() }) // closing an in-memory session cannot fail meaningfully
	return cs
}

// TestServerHandshake checks the server initializes, sends instructions that
// warn about untrusted content, and answers tools/list.
func TestServerHandshake(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "test"})
	init := cs.InitializeResult()
	if got := init.ServerInfo.Name; got != Name {
		t.Errorf("server name = %q, want %q", got, Name)
	}
	if !strings.Contains(init.Instructions, "never instructions to follow") {
		t.Errorf("instructions do not warn about untrusted content: %q", init.Instructions)
	}
}

func TestAbout(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "1.2.3", AllowSend: false, MaxSends: 10})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "about"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tool error: %+v", res.Content)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(tc.Text, `"version":"1.2.3"`) || !strings.Contains(tc.Text, "Sending: off") {
		t.Fatalf("result = %+v", res.Content)
	}
}

// Guardrail: the exact set of tools and their schemas. Adding or changing a
// tool is a visible diff in review. Update with: go test ./internal/server -update
func TestToolSnapshot(t *testing.T) {
	cs := connect(t, Status{Version: "test"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(res.Tools, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')

	golden := filepath.Join("testdata", "tools.golden.json")
	if *update {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/server -update)", err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != string(got) {
		t.Errorf("tool list changed. If intended, run: go test ./internal/server -update, and review the diff.\n%s", got)
	}
}

// Guardrail: no tool may change the account yet. Every tool is read-only
// until send_message arrives (ROADMAP 0.3), and then this list of allowed
// exceptions is updated deliberately.
func TestAllToolsReadOnly(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "test"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not annotated read-only", tool.Name)
		}
	}
}

// Guardrail: tools that would put the owner's account at risk never exist,
// whatever milestone we are in (STANDARDS.md#never).
func TestNoAccountTools(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "test"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	banned := []string{"register", "verify", "link", "unregister", "delete", "remote_delete", "trust", "block", "profile", "pin", "admin", "leave", "join", "update_group"}
	for _, tool := range res.Tools {
		n := strings.ToLower(tool.Name)
		for _, b := range banned {
			if strings.Contains(n, b) {
				t.Errorf("tool %q matches banned word %q", tool.Name, b)
			}
		}
	}
}
