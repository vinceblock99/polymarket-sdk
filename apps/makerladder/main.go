package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"

	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/engine"
	"github.com/polymarket/go-sdk/pkg/logger"
)

var (
	accountPath  = flag.String("account", "etc/account.yaml", "path to account config")
	strategyPath = flag.String("strategy", "etc/strategy.yaml", "path to strategy config")
	logDir       = flag.String("logDir", "apps/makerladder/logs", "path to store logs")
)

func main() {
	flag.Parse()

	cfg, err := appconfig.LoadConfig(*accountPath, *strategyPath)
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}
	if err := cfg.Validate(); err != nil {
		logger.Error("invalid config", "error", err)
		os.Exit(1)
	}

	// Initialize global logger, writing to apps/makerladder/logs
	cleanup := logger.Init(cfg.Strategy.System.LogLevel, *logDir)
	defer cleanup()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	eng, err := engine.NewEngine(cfg)
	if err != nil {
		logger.Error("failed to create engine", "error", err)
		os.Exit(1)
	}
	eng.SetLogDir(*logDir)

	if err := eng.Start(ctx); err != nil {
		logger.Error("engine start failed", "error", err)
		os.Exit(1)
	}

	<-ctx.Done()

	if err := eng.Stop(); err != nil {
		logger.Error("engine stop failed", "error", err)
		os.Exit(1)
	}
}
