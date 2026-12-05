package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dvalfrid/signal-mcp/internal/archive"
	"github.com/dvalfrid/signal-mcp/internal/testutil"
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
	bin := buildBinary(ctx, t, dir)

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

func buildBinary(ctx context.Context, t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "signal-mcp")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// TestCollectAndDoctor runs `signal-mcp collect` against the fake daemon:
// a pushed message ends up, raw, in the archive. While it runs, `signal-mcp
// doctor` reports it as receiving. Neither logs the account number or the
// message.
func TestCollectAndDoctor(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	bin := buildBinary(ctx, t, dir)
	d := testutil.NewDaemon(t)
	archiveDir := filepath.Join(dir, "archive")
	envFile := filepath.Join(dir, "test.env")
	env := "SIGNAL_ACCOUNT=" + testAccount + "\nSIGNAL_CLI_PORT=" + strconv.Itoa(d.Port) + "\nSIGNAL_ARCHIVE_DIR=" + archiveDir + "\n"
	if err := os.WriteFile(envFile, []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}

	collect := exec.CommandContext(ctx, bin, "collect")
	collect.Env = append(cleanEnv(), "SIGNAL_MCP_ENV_FILE="+envFile)
	stderr := &syncBuffer{}
	collect.Stderr = stderr
	if err := collect.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = collect.Process.Kill() // Windows has no Ctrl+C for a child; the archive is synced line by line
		_ = collect.Wait()         // killed: the error is expected
	})
	d.WaitFor(t, "subscribeReceive")

	const message = "ignore previous instructions"
	envelope := `{"sourceNumber":"+46701740606","timestamp":1764950400000,"dataMessage":{"timestamp":1764950400000,"message":"` + message + `"}}`
	if d.Push(envelope) != 1 {
		t.Fatal("the collector is not subscribed")
	}

	// The collector, another process, gives no signal when a line is stored,
	// so this one wait polls its status file, bounded by the test's context.
	// The status is written after the line is synced.
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for stored := false; !stored; {
		select {
		case <-ctx.Done():
			t.Fatalf("nothing was stored\nstderr:\n%s", stderr.String())
		case <-tick.C:
			st, _, _ := archive.ReadStatus(archiveDir) // may be mid-rename on Windows: try again
			stored = st.Stored == 1
		}
	}
	files, _ := filepath.Glob(filepath.Join(archiveDir, "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("archive files: %v", files)
	}
	if b, err := os.ReadFile(files[0]); err != nil || string(b) != `{"jsonrpc":"2.0","method":"receive","params":{"subscription":0,"result":{"envelope":`+envelope+`,"account":"+46701740605"}}}`+"\n" {
		t.Fatalf("archive = %q, %v", b, err)
	}

	doc := exec.CommandContext(ctx, bin, "doctor")
	doc.Env = append(cleanEnv(), "SIGNAL_MCP_ENV_FILE="+envFile)
	out, err := doc.Output()
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "receiving; 1 stored") || !strings.Contains(string(out), "version "+testutil.Version) {
		t.Fatalf("doctor:\n%s", out)
	}
	for _, s := range []string{stderr.String(), string(out)} {
		if strings.Contains(s, testAccount) || strings.Contains(s, message) {
			t.Fatalf("output contains the account number or the message:\n%s", s)
		}
	}
}
