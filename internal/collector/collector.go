// Package collector is `signal-mcp collect`: the always-on receiver. It
// keeps one connection to the signal-cli daemon (started with
// --receive-mode manual), the only one that subscribes to receiving, and
// stores every line the daemon sends in the archive before reading the next
// (docs/design.md §2).
//
// Design decisions:
//
//   - If storing fails, the collector stops instead of receiving on: while it
//     is stopped, messages wait on Signal's server; received and not stored,
//     they would be lost for this device. Task Scheduler restarts it.
//   - If the daemon goes away, it reconnects with a growing pause (up to a
//     minute), forever: the daemon may be restarting or updating.
//   - It logs metadata only (counts, reconnects), never a message, number or
//     name, and writes its state to the archive folder for `doctor`.
package collector

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/dvalfrid/signal-mcp/internal/archive"
	"github.com/dvalfrid/signal-mcp/internal/signalcli"
)

// Collector receives from the daemon into the archive.
type Collector struct {
	client *signalcli.Client
	writer *archive.Writer
	dir    string
	log    *slog.Logger

	minBackoff, maxBackoff time.Duration
	heartbeat              time.Duration

	mu sync.Mutex // guards st and status file writes
	st archive.Status

	// onStored, if set, is called after each stored line (tests).
	onStored func()
}

// New returns a collector that stores into w, whose folder is dir.
func New(client *signalcli.Client, w *archive.Writer, dir string, log *slog.Logger) *Collector {
	return &Collector{
		client: client, writer: w, dir: dir, log: log,
		minBackoff: time.Second, maxBackoff: time.Minute, heartbeat: 5 * time.Minute,
	}
}

// Run receives until ctx is cancelled or a line cannot be stored.
func (c *Collector) Run(ctx context.Context) error {
	defer c.report(func(st *archive.Status) { st.Receiving, st.Stopped = false, true })

	beatCtx, stopBeat := context.WithCancel(ctx)
	defer stopBeat()
	go func() {
		t := time.NewTicker(c.heartbeat)
		defer t.Stop()
		for {
			select {
			case <-beatCtx.Done():
				return
			case <-t.C:
				c.report(nil)
			}
		}
	}()

	backoff := c.minBackoff
	for {
		c.log.Info("connecting to signal-cli")
		var storeErr error
		err := c.client.Subscribe(ctx,
			func() {
				backoff = c.minBackoff
				c.log.Info("receiving")
				c.report(func(st *archive.Status) { st.Receiving = true })
			},
			func(line []byte) error {
				if err := c.writer.Append(line); err != nil {
					storeErr = err
					return err
				}
				c.report(func(st *archive.Status) { st.Stored++ })
				if c.onStored != nil {
					c.onStored()
				}
				return nil
			})
		c.report(func(st *archive.Status) { st.Receiving = false })
		if storeErr != nil {
			return fmt.Errorf("store a received message (stopped receiving): %w", storeErr)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.log.Warn("not receiving; retrying", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, c.maxBackoff)
	}
}

// report updates the state with change (if any) and writes it for doctor.
// A status that cannot be written is logged: it must never stop receiving.
func (c *Collector) report(change func(*archive.Status)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if change != nil {
		change(&c.st)
	}
	c.st.Updated = time.Now().UTC()
	if err := archive.WriteStatus(c.dir, c.st); err != nil {
		c.log.Warn("could not write the collector status", "err", err)
	}
}
