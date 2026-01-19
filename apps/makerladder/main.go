package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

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

	logger := buildLogger(cfg.Strategy.System.LogLevel)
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

func buildLogger(level string) *slog.Logger {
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

	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	return slog.New(handler).With("app", "makerladder", "ts", time.Now().UTC().Format(time.RFC3339))
}
