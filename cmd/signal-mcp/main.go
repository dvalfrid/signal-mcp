// Command signal-mcp is an MCP server (stdio) that gives Claude controlled
// access to the owner's Signal account through a signal-cli daemon on
// localhost, linked as a secondary device.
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
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dvalfrid/signal-mcp/internal/config"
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

	if err := run(logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	envFile, err := envFilePath()
	if err != nil {
		return err
	}
	dotenv, err := config.ReadDotEnv(envFile)
	if err != nil {
		return err
	}
	cfg, err := config.Load(config.Lookup(dotenv))
	if err != nil {
		return fmt.Errorf("%w (settings file: %s)", err, envFile)
	}
	// Config.LogValue leaves out the account number.
	logger.Info("starting", "version", version, "config", cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	st := server.Status{Version: version, AllowSend: cfg.AllowSend, MaxSends: cfg.MaxSends}
	err = server.New(st, signalcli.New(cfg.Addr())).Run(ctx, &mcp.StdioTransport{})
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
