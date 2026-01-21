package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/strategy"
	"github.com/polymarket/go-sdk/pkg/logger"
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

	// Use logger from pkg/logger, writing to apps/makerladder/logs
	l, cleanup := logger.BuildLogger(cfg.Strategy.System.LogLevel, "apps/makerladder/logs")
	if cleanup != nil {
		defer cleanup()
	}
	// Add app tag
	l = l.With("app", "makerladder")
	slog.SetDefault(l)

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
