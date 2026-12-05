// Command signal-mcp is an MCP server (stdio) that gives Claude controlled
// access to the owner's Signal account through a signal-cli daemon on
// localhost, linked as a secondary device.
//
// Usage:
//
//	signal-mcp            the MCP server, on stdio (started by Claude)
//	signal-mcp collect    the always-on receiver: stores incoming messages in
//	                      the local archive (run by Task Scheduler)
//	signal-mcp doctor     checks the setup and prints what it found
//
// Settings come from the environment, or from a .env file: the one named by
// SIGNAL_MCP_ENV_FILE, else .env next to the executable. The environment wins
// over the file.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dvalfrid/signal-mcp/internal/archive"
	"github.com/dvalfrid/signal-mcp/internal/collector"
	"github.com/dvalfrid/signal-mcp/internal/config"
	diag "github.com/dvalfrid/signal-mcp/internal/doctor"
	"github.com/dvalfrid/signal-mcp/internal/server"
	"github.com/dvalfrid/signal-mcp/internal/signalcli"
)

// version is set at build time: -ldflags "-X main.version=...".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		_, _ = fmt.Fprintln(os.Stderr, "signal-mcp", version) // stdout is reserved for MCP
		return
	}

	// stdout carries the MCP protocol; all logging goes to stderr.
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	switch cmd := flag.Arg(0); cmd {
	case "":
		if err := run(logger); err != nil {
			logger.Error("server stopped", "err", err)
			os.Exit(1)
		}
	case "collect":
		if err := collect(logger); err != nil {
			logger.Error("collector stopped", "err", err)
			os.Exit(1)
		}
	case "doctor":
		// Not the MCP server: stdout is free for the report.
		if !doctor(context.Background(), os.Stdout) {
			os.Exit(1)
		}
	default:
		_, _ = fmt.Fprintf(os.Stderr, "unknown command %q: use collect, doctor, or no command for the MCP server\n", cmd)
		os.Exit(2)
	}
}

// loadConfig reads the settings, and says which file they came from.
func loadConfig() (config.Config, string, error) {
	envFile, err := envFilePath()
	if err != nil {
		return config.Config{}, "", err
	}
	dotenv, err := config.ReadDotEnv(envFile)
	if err != nil {
		return config.Config{}, envFile, err
	}
	cfg, err := config.Load(config.Lookup(dotenv))
	if err != nil {
		return config.Config{}, envFile, fmt.Errorf("%w (settings file: %s)", err, envFile)
	}
	return cfg, envFile, nil
}

func run(logger *slog.Logger) error {
	cfg, _, err := loadConfig()
	if err != nil {
		return err
	}
	// Config.LogValue leaves out the account number.
	logger.Info("starting", "version", version, "config", cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	st := server.Status{Version: version, AllowSend: cfg.AllowSend, MaxSends: cfg.MaxSends, ArchiveDir: cfg.ArchiveDir}
	err = server.New(st, signalcli.New(cfg.Addr())).Run(ctx, &mcp.StdioTransport{})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func doctor(ctx context.Context, w io.Writer) bool {
	cfg, envFile, err := loadConfig()
	if err != nil {
		_, _ = fmt.Fprintf(w, "[FAIL] settings     %v\n", err) // a report on the console; the error never holds the account number
		return false
	}
	return diag.Check(ctx, w, cfg, envFile, version, time.Now())
}

func collect(logger *slog.Logger) error {
	cfg, _, err := loadConfig()
	if err != nil {
		return err
	}
	logger.Info("collector starting", "version", version, "config", cfg)
	w, err := archive.NewWriter(cfg.ArchiveDir)
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }() // every line was synced when it was written

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err = collector.New(signalcli.New(cfg.Addr()), w, cfg.ArchiveDir, logger).Run(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func envFilePath() (string, error) {
	if p := os.Getenv("SIGNAL_MCP_ENV_FILE"); p != "" {
		return p, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	return filepath.Join(filepath.Dir(exe), ".env"), nil
}
