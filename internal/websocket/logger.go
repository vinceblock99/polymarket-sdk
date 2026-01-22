package websocket

import (
	"fmt"
	"log"
	"log/slog"
	"sync"

	"github.com/polymarket/go-sdk/pkg/logger"
)

// wsLoggerState 管理 ws.log 的全局状态
var (
	wsLoggerMu       sync.Mutex
	wsLoggerInstance Logger
	wsLoggerCleanup  func()
)

// defaultLogger 默认日志实现（使用标准 log 包）
type defaultLogger struct{}

func (d *defaultLogger) Printf(format string, v ...any) {
	log.Printf(format, v...)
}

// slogAdapter 将 *slog.Logger 适配为 Printf 接口
type slogAdapter struct {
	logger *slog.Logger
}

func (a *slogAdapter) Printf(format string, v ...any) {
	a.logger.Info(fmt.Sprintf(format, v...))
}

// getLogger 获取日志器
// 如果配置了 LogDir，则创建独立的 ws.log 文件
// 否则使用默认的标准 log 输出
func getLogger(config *Config) Logger {
	if config == nil {
		return &defaultLogger{}
	}

	// 如果配置了 LogDir，使用 ws.log 文件
	if config.LogDir != "" {
		return getOrCreateWSLogger(config.LogDir, config.LogLevel)
	}

	return &defaultLogger{}
}

// getOrCreateWSLogger 获取或创建 WS 日志器（单例）
func getOrCreateWSLogger(logDir, logLevel string) Logger {
	wsLoggerMu.Lock()
	defer wsLoggerMu.Unlock()

	if wsLoggerInstance != nil {
		return wsLoggerInstance
	}

	if logLevel == "" {
		logLevel = "info"
	}

	slogLogger, cleanup := logger.BuildWSLogger(logLevel, logDir)
	wsLoggerInstance = &slogAdapter{logger: slogLogger}
	wsLoggerCleanup = cleanup

	return wsLoggerInstance
}

// CloseWSLogger 关闭 WS 日志文件
// 应在程序退出时调用
func CloseWSLogger() {
	wsLoggerMu.Lock()
	defer wsLoggerMu.Unlock()

	if wsLoggerCleanup != nil {
		wsLoggerCleanup()
		wsLoggerCleanup = nil
	}
	wsLoggerInstance = nil
}

// NopLogger 空日志实现（禁用日志输出）
type NopLogger struct{}

func (n *NopLogger) Printf(format string, v ...any) {}
