// Package config loads and validates the server's settings from the
// environment and an optional .env file.
//
// signal-mcp talks to a signal-cli daemon that runs on this machine as a
// linked device of the owner's Signal account. The daemon's JSON-RPC port has
// no authentication, so it must only ever be a loopback address: anything
// else is refused at start-up.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Environment variable names.
const (
	EnvAccount   = "SIGNAL_ACCOUNT"
	EnvHost      = "SIGNAL_CLI_HOST"
	EnvPort      = "SIGNAL_CLI_PORT"
	EnvAllowSend = "SIGNAL_ALLOW_SEND"
	EnvMaxSends  = "SIGNAL_MAX_SENDS"
	// EnvArchiveDir overrides where the collector stores received messages.
	EnvArchiveDir = "SIGNAL_ARCHIVE_DIR"
)

// Defaults.
const (
	DefaultHost = "127.0.0.1"
	// DefaultPort is the port used in this project's docs for
	// `signal-cli daemon --tcp 127.0.0.1:7583`.
	DefaultPort = 7583
	// DefaultMaxSends caps messages sent per server run: a guard against a
	// fooled assistant, and against looking like a spammer to Signal.
	DefaultMaxSends = 10
	// maxMaxSends is the highest cap the owner may configure.
	maxMaxSends = 100
)

// e164 is a phone number in international format: +, country code, number.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// Config is the validated configuration.
type Config struct {
	// Account is the owner's number in E.164 format, as signal-cli knows it.
	// Personal data: never logged and never returned by a tool.
	Account   string
	Host      string
	Port      int
	AllowSend bool
	MaxSends  int
	// ArchiveDir is the folder of the local message archive: the owner's
	// messages, so it is not logged either (the path holds the user name).
	ArchiveDir string
}

// Addr returns host:port of the signal-cli JSON-RPC daemon.
func (c Config) Addr() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

// LogValue lets a Config be logged safely: the account number is left out.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("host", c.Host),
		slog.Int("port", c.Port),
		slog.Bool("allow_send", c.AllowSend),
		slog.Int("max_sends", c.MaxSends),
	)
}

// Load builds a Config from lookup, which returns a variable's value and
// whether it is set (os.LookupEnv, or a map in tests).
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}

	cfg := Config{
		Account: get(EnvAccount),
		Host:    get(EnvHost),
	}
	if cfg.Host == "" {
		cfg.Host = DefaultHost
	}

	var errs []error
	switch {
	case cfg.Account == "":
		errs = append(errs, fmt.Errorf("%s is not set: the number of the Signal account signal-cli is linked to, e.g. +46701740605", EnvAccount))
	case !e164.MatchString(cfg.Account):
		// The value is not echoed back: it is the owner's phone number.
		errs = append(errs, fmt.Errorf("%s is not a number in international format (+ and digits)", EnvAccount))
	}
	if !IsLocalHost(cfg.Host) {
		errs = append(errs, fmt.Errorf("%s=%q: only 127.0.0.1, ::1 or localhost are allowed; the signal-cli daemon has no authentication and must run on this machine", EnvHost, cfg.Host))
	}

	var err error
	if cfg.Port, err = port(get(EnvPort), DefaultPort, EnvPort); err != nil {
		errs = append(errs, err)
	}

	switch v := get(EnvAllowSend); v {
	case "", "0", "false":
		cfg.AllowSend = false
	case "1", "true":
		cfg.AllowSend = true
	default:
		errs = append(errs, fmt.Errorf("%s=%q: use 1 or 0", EnvAllowSend, v))
	}

	cfg.MaxSends = DefaultMaxSends
	if v := get(EnvMaxSends); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 1 || n > maxMaxSends {
			errs = append(errs, fmt.Errorf("%s=%q: a number from 1 to %d", EnvMaxSends, v, maxMaxSends))
		} else {
			cfg.MaxSends = n
		}
	}

	cfg.ArchiveDir = get(EnvArchiveDir)
	if cfg.ArchiveDir == "" {
		cfg.ArchiveDir = defaultArchiveDir(lookup)
	}
	// Empty (no default on this system) is reported by whatever needs the
	// archive, so the server still starts for the lookup tools.
	if cfg.ArchiveDir != "" && !filepath.IsAbs(cfg.ArchiveDir) {
		errs = append(errs, fmt.Errorf("%s must be an absolute path", EnvArchiveDir))
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// defaultArchiveDir is %LOCALAPPDATA%\signal-mcp\archive on Windows: the
// owner's own app data, apart from the install folder
// (%LOCALAPPDATA%\Programs\signal-mcp), so uninstalling never touches it.
// Elsewhere it follows the XDG base directories. Empty if there is none.
func defaultArchiveDir(lookup func(string) (string, bool)) string {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}
	if runtime.GOOS == "windows" {
		if base := get("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "signal-mcp", "archive")
		}
		return ""
	}
	if base := get("XDG_DATA_HOME"); base != "" {
		return filepath.Join(base, "signal-mcp", "archive")
	}
	if home := get("HOME"); home != "" {
		return filepath.Join(home, ".local", "share", "signal-mcp", "archive")
	}
	return ""
}

// IsLocalHost reports whether host is the loopback address or "localhost".
func IsLocalHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func port(v string, def int, name string) (int, error) {
	if v == "" {
		return def, nil
	}
	p, err := strconv.Atoi(v)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("%s=%q: not a port number", name, v)
	}
	return p, nil
}

// ReadDotEnv parses a .env file: KEY=VALUE lines, '#' comments, optional
// single or double quotes around the value. A missing file is not an error:
// the settings may come from the environment instead.
func ReadDotEnv(path string) (map[string]string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the path is the operator's own config file
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() // read-only file

	vars := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(strings.TrimPrefix(key, "export "))
		if !ok || key == "" {
			// The line is not echoed back: it could hold personal data.
			return nil, fmt.Errorf("%s line %d: expected KEY=VALUE", path, n)
		}
		vars[key] = unquote(strings.TrimSpace(value))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return vars, nil
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// Lookup returns a lookup function where the process environment wins over
// values from a .env file.
func Lookup(dotenv map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		v, ok := dotenv[key]
		return v, ok
	}
}
