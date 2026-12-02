package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testAccount = "+46701740605" // PTS reserves 070-1740605 to 070-1740699 for fiction: never a real subscriber

// TestBinaryOverStdio builds the real binary and drives it the way an MCP
// client does: over stdin/stdout, configured by a .env file. It catches
// anything that breaks the stdio protocol (a stray write to stdout) and
// checks configuration loading end to end.
func TestBinaryOverStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dir := t.TempDir()
	bin := filepath.Join(dir, "signal-mcp")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	envFile := filepath.Join(dir, "test.env")
	if err := os.WriteFile(envFile, []byte("SIGNAL_ACCOUNT="+testAccount+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = append(cleanEnv(), "SIGNAL_MCP_ENV_FILE="+envFile)
	// The process writes stderr from another goroutine while the test reads
	// it: the buffer must be synchronised.
	stderr := &syncBuffer{}
	cmd.Stderr = stderr

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v\nstderr:\n%s", err, stderr.String())
	}
	defer func() { _ = cs.Close() }() // stops the process

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "about"})
	if err != nil {
		t.Fatalf("call: %v\nstderr:\n%s", err, stderr.String())
	}
	if res.IsError {
		t.Fatalf("tool error: %+v\nstderr:\n%s", res.Content, stderr.String())
	}
	if strings.Contains(stderr.String(), testAccount) {
		t.Fatal("the account number appears in the server's log output")
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// cleanEnv is the test's environment without SIGNAL_* variables, so a
// developer's own settings cannot leak into (or satisfy) the test.
func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SIGNAL_") {
			out = append(out, kv)
		}
	}
	return out
}
