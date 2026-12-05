// Package doctor is `signal-mcp doctor`: it checks the setup and prints a
// short report for the owner. It only reads: it asks the daemon for its
// version and looks at the archive folder, and touches nothing.
//
// The report shows local paths (the owner's own machine), never the account
// number, and never anything from a message.
package doctor

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/dvalfrid/signal-mcp/internal/archive"
	"github.com/dvalfrid/signal-mcp/internal/config"
	"github.com/dvalfrid/signal-mcp/internal/signalcli"
)

// staleAfter is how long the collector's status may go unwritten before it
// counts as not running: it writes every five minutes while it runs.
const staleAfter = 15 * time.Minute

// Check prints the report to w and reports whether everything is in order.
// now is the current time (a parameter for tests).
func Check(ctx context.Context, w io.Writer, cfg config.Config, envFile, version string, now time.Time) bool {
	ok := true
	line := func(good bool, what, detail string) {
		mark := "ok  "
		if !good {
			mark, ok = "FAIL", false
		}
		_, _ = fmt.Fprintf(w, "[%s] %-12s %s\n", mark, what, detail) // a report on the console
	}
	info := func(what, detail string) {
		_, _ = fmt.Fprintf(w, "       %-12s %s\n", what, detail) // a report on the console
	}

	line(true, "signal-mcp", version)
	line(true, "settings", envFile)

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if v, err := signalcli.New(cfg.Addr()).Version(ctx); err != nil {
		line(false, "signal-cli", err.Error())
	} else {
		line(true, "signal-cli", fmt.Sprintf("version %s, daemon at %s", v, cfg.Addr()))
	}

	if cfg.ArchiveDir == "" {
		line(false, "archive", "no folder: set "+config.EnvArchiveDir)
		return ok
	}
	last, err := archive.LastWrite(cfg.ArchiveDir)
	switch {
	case err != nil:
		line(false, "archive", err.Error())
	case last.IsZero():
		line(true, "archive", cfg.ArchiveDir+" (no messages stored yet)")
	default:
		line(true, "archive", cfg.ArchiveDir)
		info("", "last message stored "+ago(now, last))
	}

	st, found, err := archive.ReadStatus(cfg.ArchiveDir)
	switch {
	case err != nil:
		line(false, "collector", err.Error())
	case !found:
		line(false, "collector", "has never run: start `signal-mcp collect` (docs/design.md section 4)")
	case st.Stopped:
		line(false, "collector", "stopped "+ago(now, st.Updated))
	case now.Sub(st.Updated) > staleAfter:
		line(false, "collector", "not running: last seen "+ago(now, st.Updated)+" (it crashed, or the computer slept)")
	case !st.Receiving:
		line(false, "collector", "running, but not connected to signal-cli; it keeps retrying")
	default:
		line(true, "collector", fmt.Sprintf("receiving; %d stored since it started", st.Stored))
	}
	return ok
}

func ago(now, t time.Time) string {
	d := now.Sub(t).Round(time.Minute)
	if d < time.Minute {
		return "just now"
	}
	return fmt.Sprintf("%s ago (%s)", d, t.Local().Format("2006-01-02 15:04"))
}
