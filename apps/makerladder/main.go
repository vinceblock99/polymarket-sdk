package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/engine"
	"github.com/polymarket/go-sdk/pkg/logger"
)

var (
	// Account source: "local" (default) or "aws"
	accountSource = flag.String("account-source", "local", "account config source: local or aws")
	accountPath   = flag.String("account", "etc/account.yaml", "path to account config (when source=local)")
	accountSecret = flag.String("account-secret", "", "AWS secret name for account config (when source=aws)")
	strategyPath  = flag.String("strategy", "etc/strategy.yaml", "path to strategy config")
	logDir        = flag.String("logDir", "apps/makerladder/logs", "path to store logs")
)

func main() {
	flag.Parse()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	cfg, err := appconfig.LoadConfigWithSource(ctx, appconfig.LoadOptions{
		AccountSource: *accountSource,
		AccountPath:   *accountPath,
		AccountSecret: *accountSecret,
		StrategyPath:  *strategyPath,
	})
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// DEBUG: 打印脱敏后的账户配置，验证 AWS 配置加载
	fmt.Println("=== Account Config (masked) ===")
	fmt.Println(cfg.Account.DebugString())
	fmt.Println("================================")
	return // 测试完成后删除此行

	// Initialize global logger, writing to apps/makerladder/logs
	cleanup := logger.Init(cfg.Strategy.System.LogLevel, *logDir)
	defer cleanup()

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
