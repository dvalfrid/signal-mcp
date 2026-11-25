package signalcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
)

// The connection's deadline can fire before the context's timer: ctx.Err() is
// still nil, but the caller must see the same deadline error.
func TestCtxErrSocketDeadline(t *testing.T) {
	t.Parallel()
	err := ctxErr(context.Background(), fmt.Errorf("read: %w", os.ErrDeadlineExceeded))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	other := errors.New("connection reset")
	if got := ctxErr(context.Background(), other); !errors.Is(got, other) || errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want it unchanged", got)
	}
}
