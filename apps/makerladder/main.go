package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/strategy"
)

func main() {
	accountPath := flag.String("account", "etc/account.yaml", "path to account config")
	strategyPath := flag.String("strategy", "etc/strategy.yaml", "path to strategy config")
	flag.Parse()

	cfg, err := appconfig.LoadConfig(*accountPath, *strategyPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}
	if err := cfg.Validate(); err != nil {
		slog.Error("invalid config", "error", err)
		os.Exit(1)
	}

	logger, cleanup := buildLogger(cfg.Strategy.System.LogLevel)
	if cleanup != nil {
		defer cleanup()
	}
	slog.SetDefault(logger)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	engine, err := strategy.NewEngine(cfg)
	if err != nil {
		slog.Error("failed to create engine", "error", err)
		os.Exit(1)
	}

	if err := engine.Start(ctx); err != nil {
		slog.Error("engine start failed", "error", err)
		os.Exit(1)
	}

	<-ctx.Done()

	if err := engine.Stop(); err != nil {
		slog.Error("engine stop failed", "error", err)
		os.Exit(1)
	}
}

func buildLogger(level string) (*slog.Logger, func()) {
	// Setup log directory
	logDir := "logs"
	if err := os.MkdirAll(logDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create log directory: %v\n", err)
	}

	// Open log file
	logFile := filepath.Join(logDir, "makerladder.log")
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	var w io.Writer = os.Stdout
	var cleanup func()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open log file: %v, logging to stdout only\n", err)
	} else {
		w = io.MultiWriter(os.Stdout, f)
		cleanup = func() { f.Close() }
	}

	level = strings.ToLower(strings.TrimSpace(level))
	var logLevel slog.Level
	switch level {
	case "debug":
		logLevel = slog.LevelDebug
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	handler := slog.NewTextHandler(w, &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	return slog.New(handler).With("app", "makerladder"), cleanup
}
