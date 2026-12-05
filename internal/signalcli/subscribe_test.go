package signalcli_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dvalfrid/signal-mcp/internal/signalcli"
	"github.com/dvalfrid/signal-mcp/internal/testutil"
)

const envelope = `{"sourceNumber":"+46701740606","timestamp":1764950400000,"dataMessage":{"timestamp":1764950400000,"message":"Hej"}}`

// subscribe runs Subscribe in the background and returns the lines it
// receives and its result. A non-nil fail is what storing every line returns.
func subscribe(ctx context.Context, t *testing.T, d *testutil.Daemon, fail error) (<-chan string, <-chan error) {
	t.Helper()
	lines := make(chan string, 16)
	done := make(chan error, 1)
	onLine := func(l []byte) error {
		if fail != nil {
			return fail
		}
		lines <- string(l)
		return nil
	}
	go func() { done <- signalcli.New(d.Addr).Subscribe(ctx, nil, onLine) }()
	d.WaitFor(t, "subscribeReceive")
	return lines, done
}

func TestSubscribeReceivesUntilCancelled(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	ctx, cancel := context.WithCancel(context.Background())
	lines, done := subscribe(ctx, t, d, nil)

	if n := d.Push(envelope); n != 1 {
		t.Fatalf("pushed to %d connections, want 1", n)
	}
	got := <-lines
	if !strings.Contains(got, `"method":"receive"`) || !strings.Contains(got, envelope) {
		t.Fatalf("line = %s", got)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Subscribe = %v, want context.Canceled", err)
	}
	d.WaitFor(t, "unsubscribeReceive")
}

func TestSubscribeReportsDaemonGone(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	_, done := subscribe(context.Background(), t, d, nil)
	d.DropSubscribers()
	// ErrDaemonClosed on a clean close; a reset connection is a read error.
	if err := <-done; err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("Subscribe = %v, want ErrDaemonClosed or a read error", err)
	}
}

// A line that cannot be stored stops receiving at once: nothing more is read
// from the daemon and acknowledged without being stored.
func TestSubscribeStopsWhenALineFails(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	errDisk := errors.New("disk full")
	_, done := subscribe(context.Background(), t, d, errDisk)
	d.Push(envelope)
	if err := <-done; !errors.Is(err, errDisk) {
		t.Fatalf("Subscribe = %v, want the onLine error", err)
	}
}

func TestSubscribeNoDaemon(t *testing.T) {
	t.Parallel()
	err := signalcli.New("127.0.0.1:1").Subscribe(context.Background(), nil, func([]byte) error { return nil })
	if err == nil {
		t.Fatal("Subscribe without a daemon succeeded")
	}
}
