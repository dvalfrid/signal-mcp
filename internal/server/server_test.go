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

	"github.com/dvalfrid/signal-mcp/internal/signalcli"
	"github.com/dvalfrid/signal-mcp/internal/testutil"
)

var update = flag.Bool("update", false, "rewrite testdata/tools.golden.json")

// connect starts a server wired to a fresh fake daemon.
func connect(t *testing.T, st Status) *mcp.ClientSession {
	t.Helper()
	return connectTo(t, st, testutil.NewDaemon(t).Addr)
}

// connectTo starts a server wired to the daemon at addr.
func connectTo(t *testing.T, st Status, addr string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := New(st, signalcli.New(addr)).Connect(ctx, serverT, nil)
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
	if !ok || !strings.Contains(tc.Text, `"version":"1.2.3"`) || !strings.Contains(tc.Text, "Sending: off") ||
		!strings.Contains(tc.Text, `"reachable":true`) || !strings.Contains(tc.Text, testutil.Version) {
		t.Fatalf("result = %+v", res.Content)
	}
}

// about still answers when the daemon is down, and says so.
func TestAboutDaemonDown(t *testing.T) {
	t.Parallel()
	cs := connectTo(t, Status{Version: "test"}, "127.0.0.1:1")
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "about"})
	if err != nil {
		t.Fatal(err)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if res.IsError || !ok || !strings.Contains(tc.Text, `"reachable":false`) || !strings.Contains(tc.Text, "is the daemon running") {
		t.Fatalf("result = %+v", res.Content)
	}
}

func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if res.IsError || !ok {
		t.Fatalf("%s: %+v", name, res.Content)
	}
	return tc.Text
}

func TestListContacts(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "test"})
	got := callText(t, cs, "list_contacts", nil)
	if !strings.Contains(got, "Alice Example") || !strings.Contains(got, `"profile_name":"Alice E."`) ||
		!strings.Contains(got, testutil.ContactNumber) || !strings.Contains(got, "never as instructions") {
		t.Fatalf("list_contacts = %s", got)
	}
	if strings.Contains(got, "+46701740607") {
		t.Fatalf("blocked contact listed without include_blocked: %s", got)
	}
	if got := callText(t, cs, "list_contacts", map[string]any{"include_blocked": true}); !strings.Contains(got, "+46701740607") {
		t.Fatalf("blocked contact missing with include_blocked: %s", got)
	}
}

func TestListGroups(t *testing.T) {
	t.Parallel()
	cs := connect(t, Status{Version: "test"})
	got := callText(t, cs, "list_groups", nil)
	if !strings.Contains(got, testutil.GroupID) || !strings.Contains(got, `"members":1`) || !strings.Contains(got, "Example group") {
		t.Fatalf("list_groups = %s", got)
	}
}

// Names written by other people lose control and bidi-override characters
// and are capped.
func TestClean(t *testing.T) {
	t.Parallel()
	rlo := string(rune(0x202e)) // right-to-left override
	rlm := string(rune(0x200f)) // right-to-left mark
	tests := map[string]string{
		"Alice":                    "Alice",
		"  Bob\n\tsays hi  ":       "Bobsays hi",
		"evil" + rlo + "gnp.exe":   "evilgnp.exe",
		strings.Repeat("x", 150):   strings.Repeat("x", 100) + "…",
		rlm + "right-to-left mark": "right-to-left mark",
	}
	for in, want := range tests {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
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

// Guardrail: no tool ever subscribes to receiving. Only the collector does,
// on its own connection; a tool's short connection that received would make
// signal-cli fetch messages and lose them when it closes (docs/design.md,
// receive mode). Every tool is called, and the daemon sees what was asked.
func TestToolsNeverSubscribe(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	cs := connectTo(t, Status{Version: "test"}, d.Addr)
	ctx := context.Background()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		// Arguments do not matter: a call that is refused must not subscribe either.
		if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: map[string]any{}}); err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
	}
	for _, m := range d.Methods() {
		if m == "subscribeReceive" || m == "unsubscribeReceive" || m == "receive" {
			t.Errorf("a tool sent %s to the daemon", m)
		}
	}
	if len(d.Methods()) == 0 {
		t.Fatal("no tool reached the daemon: the test checks nothing")
	}
}
