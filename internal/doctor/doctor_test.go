package doctor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dvalfrid/signal-mcp/internal/archive"
	"github.com/dvalfrid/signal-mcp/internal/config"
	"github.com/dvalfrid/signal-mcp/internal/testutil"
)

const testAccount = "+46701740605" // PTS reserves 070-1740605 to 070-1740699 for fiction

func cfgFor(t *testing.T, port int, dir string) config.Config {
	t.Helper()
	return config.Config{Account: testAccount, Host: "127.0.0.1", Port: port, ArchiveDir: dir}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		status *archive.Status
		ok     bool
		want   string
	}{
		{"never ran", nil, false, "has never run"},
		{"receiving", &archive.Status{Updated: now.Add(-time.Minute), Receiving: true, Stored: 3}, true, "receiving; 3 stored"},
		{"reconnecting", &archive.Status{Updated: now.Add(-time.Minute)}, false, "not connected"},
		{"stale", &archive.Status{Updated: now.Add(-time.Hour), Receiving: true}, false, "not running"},
		{"stopped", &archive.Status{Updated: now.Add(-time.Hour), Stopped: true}, false, "stopped"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if tt.status != nil {
				if err := archive.WriteStatus(dir, *tt.status); err != nil {
					t.Fatal(err)
				}
			}
			var out strings.Builder
			ok := Check(context.Background(), &out, cfgFor(t, d.Port, dir), "test.env", "test", now)
			if ok != tt.ok || !strings.Contains(out.String(), tt.want) {
				t.Fatalf("ok = %v, report:\n%s\nwant ok = %v and %q", ok, out.String(), tt.ok, tt.want)
			}
			if !strings.Contains(out.String(), "version "+testutil.Version) {
				t.Errorf("report does not show signal-cli's version:\n%s", out.String())
			}
			if strings.Contains(out.String(), testAccount) {
				t.Error("the report contains the account number")
			}
		})
	}
}

func TestCheckDaemonDown(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if Check(context.Background(), &out, cfgFor(t, 1, t.TempDir()), "test.env", "test", time.Now()) {
		t.Fatalf("ok without a daemon:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "[FAIL] signal-cli") {
		t.Fatalf("report:\n%s", out.String())
	}
}

// doctor only reads: the daemon is asked for its version and nothing else.
func TestCheckOnlyAsksVersion(t *testing.T) {
	t.Parallel()
	d := testutil.NewDaemon(t)
	var out strings.Builder
	Check(context.Background(), &out, cfgFor(t, d.Port, t.TempDir()), "test.env", "test", time.Now())
	if got := d.Methods(); len(got) != 1 || got[0] != "version" {
		t.Fatalf("daemon got %v", got)
	}
}
