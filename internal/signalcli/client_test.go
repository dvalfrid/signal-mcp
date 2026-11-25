package signalcli_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dvalfrid/signal-mcp/internal/signalcli"
	"github.com/dvalfrid/signal-mcp/internal/testutil"
)

func TestVersionContactsGroups(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	c := signalcli.New(d.Addr)
	ctx := context.Background()

	v, err := c.Version(ctx)
	if err != nil || v != testutil.Version {
		t.Fatalf("Version = %q, %v", v, err)
	}
	contacts, err := c.Contacts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(contacts) != 2 || contacts[0].Number != testutil.ContactNumber || contacts[0].ProfileName() != "Alice E." {
		t.Fatalf("contacts = %+v", contacts)
	}
	if !contacts[1].IsBlocked || contacts[1].ProfileName() != "" {
		t.Fatalf("second contact = %+v", contacts[1])
	}
	groups, err := c.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].ID != testutil.GroupID || len(groups[0].Members) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
}

// A notification arriving before the answer (a received message pushed by
// the daemon) is skipped, and the answer still read.
func TestSkipsNotifications(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	d.NotifyBeforeAnswers()
	v, err := signalcli.New(d.Addr).Version(context.Background())
	if err != nil || v != testutil.Version {
		t.Fatalf("Version = %q, %v", v, err)
	}
}

func TestErrorCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		code int
		want error
	}{
		{-4, signalcli.ErrUntrustedKey},
		{-5, signalcli.ErrRateLimited},
		{-6, signalcli.ErrCaptcha},
	}
	for _, tt := range tests {
		d := testutil.NewDaemon(t)
		d.Handle("listContacts", func(json.RawMessage) (any, *testutil.RPCError) {
			return nil, &testutil.RPCError{Code: tt.code, Message: "x"}
		})
		_, err := signalcli.New(d.Addr).Contacts(context.Background())
		if !errors.Is(err, tt.want) {
			t.Errorf("code %d: err = %v, want %v", tt.code, err, tt.want)
		}
		var rpcErr *signalcli.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != tt.code {
			t.Errorf("code %d: not an RPCError: %v", tt.code, err)
		}
	}
}

func TestTimeout(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	d.Silent()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := signalcli.New(d.Addr).Version(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestDaemonDown(t *testing.T) {
	t.Parallel()
	// Port 1 on loopback (tcpmux) is never a signal-cli daemon.
	_, err := signalcli.New("127.0.0.1:1").Version(context.Background())
	if err == nil {
		t.Fatal("expected a connection error")
	}
}

// Guardrail: only allow-listed methods ever reach the daemon, whatever the
// client is used for.
func TestOnlyAllowedMethodsReachDaemon(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	c := signalcli.New(d.Addr)
	ctx := context.Background()
	_, _ = c.Version(ctx)
	_, _ = c.Contacts(ctx)
	_, _ = c.Groups(ctx)

	allowed := []string{"version", "listContacts", "listGroups"}
	for _, m := range d.Methods() {
		if !slices.Contains(allowed, m) {
			t.Errorf("daemon received %q, which is not allow-listed", m)
		}
	}
}
