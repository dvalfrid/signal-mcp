package signalcli

import (
	"context"
	"errors"
	"testing"

	"github.com/dvalfrid/signal-mcp/internal/testutil"
)

// Guardrail: methods that can change or endanger the account are refused by
// the client before anything is sent (STANDARDS.md#never).
func TestAccountMethodsRefused(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	c := New(d.Addr)
	for _, m := range []string{
		"register", "verify", "link", "finishLink", "addDevice", "removeDevice", "unregister",
		"deleteLocalAccountData", "trust", "block", "unblock", "updateProfile", "setPin", "removePin",
		"updateAccount", "updateGroup", "quitGroup", "joinGroup", "remoteDelete",
		"send", "sendReaction", "sendReceipt", "sendTyping", "receive",
		// Only Subscribe may send these, on its own connection: never call.
		"subscribeReceive", "unsubscribeReceive",
	} {
		if err := c.call(context.Background(), m, nil); !errors.Is(err, ErrMethodNotAllowed) {
			t.Errorf("%s: err = %v, want ErrMethodNotAllowed", m, err)
		}
	}
	if got := d.Methods(); len(got) != 0 {
		t.Fatalf("daemon received %v", got)
	}
}

// The allow-list itself: changing it is a reviewed guardrail change.
func TestAllowListIsExactly(t *testing.T) {
	t.Parallel()
	want := map[string]bool{"version": true, "listContacts": true, "listGroups": true}
	if len(allowedMethods) != len(want) {
		t.Fatalf("allowedMethods = %v", allowedMethods)
	}
	for m := range want {
		if !allowedMethods[m] {
			t.Errorf("%s missing from allowedMethods", m)
		}
	}
	wantStream := map[string]bool{"subscribeReceive": true, "unsubscribeReceive": true}
	if len(streamMethods) != len(wantStream) {
		t.Fatalf("streamMethods = %v", streamMethods)
	}
	for m := range wantStream {
		if !streamMethods[m] {
			t.Errorf("%s missing from streamMethods", m)
		}
	}
}
