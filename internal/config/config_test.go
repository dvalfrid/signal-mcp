package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testAccount = "+46701740605" // PTS reserves 070-1740605 to 070-1740699 for fiction: never a real subscriber

func lookupMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := Load(lookupMap(map[string]string{EnvAccount: testAccount}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr() != "127.0.0.1:7583" {
		t.Errorf("Addr = %q", cfg.Addr())
	}
	if cfg.AllowSend {
		t.Error("sending must be off by default")
	}
	if cfg.MaxSends != DefaultMaxSends {
		t.Errorf("MaxSends = %d", cfg.MaxSends)
	}
}

func TestLoadRejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no account", map[string]string{}, EnvAccount},
		{"account not E.164", map[string]string{EnvAccount: "0701740608"}, "international format"},
		{"remote host", map[string]string{EnvAccount: testAccount, EnvHost: "192.168.1.10"}, "only 127.0.0.1"},
		{"bad port", map[string]string{EnvAccount: testAccount, EnvPort: "70000"}, "not a port"},
		{"bad allow send", map[string]string{EnvAccount: testAccount, EnvAllowSend: "yes"}, "use 1 or 0"},
		{"max sends too high", map[string]string{EnvAccount: testAccount, EnvMaxSends: "1000"}, EnvMaxSends},
		{"max sends zero", map[string]string{EnvAccount: testAccount, EnvMaxSends: "0"}, EnvMaxSends},
		{"relative archive dir", map[string]string{EnvAccount: testAccount, EnvArchiveDir: "archive"}, EnvArchiveDir},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load(lookupMap(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

// The owner's phone number is personal data: it must not appear in errors
// or in a logged Config.
func TestAccountNeverEchoed(t *testing.T) {
	t.Parallel()
	_, err := Load(lookupMap(map[string]string{EnvAccount: "0701740608"}))
	if err == nil || strings.Contains(err.Error(), "0701740608") {
		t.Fatalf("err = %v", err)
	}
	cfg, err := Load(lookupMap(map[string]string{EnvAccount: testAccount}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cfg.LogValue().String(), testAccount) {
		t.Fatal("LogValue contains the account number")
	}
}

func TestArchiveDir(t *testing.T) {
	t.Parallel()
	base := t.TempDir() // absolute on every system
	cfg, err := Load(lookupMap(map[string]string{EnvAccount: testAccount, "LOCALAPPDATA": base, "XDG_DATA_HOME": base}))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "signal-mcp", "archive"); cfg.ArchiveDir != want {
		t.Errorf("default ArchiveDir = %q, want %q", cfg.ArchiveDir, want)
	}
	own := filepath.Join(base, "own")
	cfg, err = Load(lookupMap(map[string]string{EnvAccount: testAccount, EnvArchiveDir: own}))
	if err != nil || cfg.ArchiveDir != own {
		t.Fatalf("ArchiveDir = %q, %v; want %q", cfg.ArchiveDir, err, own)
	}
	if strings.Contains(cfg.LogValue().String(), own) {
		t.Error("LogValue contains the archive path (it holds the user name)")
	}
}

func TestLocalHosts(t *testing.T) {
	t.Parallel()
	for _, h := range []string{"127.0.0.1", "::1", "localhost", "LOCALHOST"} {
		if !IsLocalHost(h) {
			t.Errorf("%q should be local", h)
		}
	}
	for _, h := range []string{"0.0.0.0", "10.0.0.1", "example.org", ""} {
		if IsLocalHost(h) {
			t.Errorf("%q should not be local", h)
		}
	}
}

func TestReadDotEnv(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	content := "# comment\nSIGNAL_ACCOUNT=\"" + testAccount + "\"\nexport SIGNAL_CLI_PORT=7600\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	vars, err := ReadDotEnv(p)
	if err != nil {
		t.Fatal(err)
	}
	if vars[EnvAccount] != testAccount || vars[EnvPort] != "7600" {
		t.Fatalf("vars = %v", vars)
	}
	missing, err := ReadDotEnv(filepath.Join(dir, "missing.env"))
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing file: %v, %v", missing, err)
	}
}
