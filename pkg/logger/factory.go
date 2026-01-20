package logger

import (
	"fmt"
	"log/slog"
	"os"
	"sync"
)

var (
	// 全局 default logger 实例
	defaultLogger LoggerInterface
	mu            sync.Once
)

// init 初始化全局 default logger
func init() {
	initDefaultLogger()
}

// initDefaultLogger 初始化默认 logger
func initDefaultLogger() {
	mu.Do(func() {
		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		})
		defaultLogger = &Logger{inner: slog.New(handler)}
	})
}

// SetLogger 设置自定义 logger
func SetLogger(logger LoggerInterface) {
	defaultLogger = logger
}

// 包级别便捷函数，直接使用 default logger

// Debug 使用 default logger 输出 Debug 日志，自动格式化键值对
func Debug(msg string, keysAndValues ...interface{}) {
	defaultLogger.Debug(msg, keysAndValues...)
}

// Info 使用 default logger 输出 Info 日志，自动格式化键值对
func Info(msg string, keysAndValues ...interface{}) {
	defaultLogger.Info(msg, keysAndValues...)
}

// Warn 使用 default logger 输出 Warn 日志，自动格式化键值对
func Warn(msg string, keysAndValues ...interface{}) {
	defaultLogger.Warn(msg, keysAndValues...)
}

// Error 使用 default logger 输出 Error 日志，自动格式化键值对
func Error(msg string, keysAndValues ...interface{}) {
	defaultLogger.Error(msg, keysAndValues...)
}

// Debugf 使用 default logger 输出格式化 Debug 日志
func Debugf(format string, args ...interface{}) {
	defaultLogger.Debugf(format, args...)
}

// Infof 使用 default logger 输出格式化 Info 日志
func Infof(format string, args ...interface{}) {
	defaultLogger.Infof(format, args...)
}

// Errorf 使用 default logger 输出格式化 Error 日志
func Errorf(format string, args ...interface{}) {
	defaultLogger.Errorf(format, args...)
}

// Slowf 使用 default logger 输出格式化 Slow 日志
func Slowf(format string, args ...interface{}) {
	defaultLogger.Slowf(format, args...)
}

// Warnf 使用 default logger 输出格式化 Warn 日志
func Warnf(format string, args ...interface{}) {
	defaultLogger.Errorf(fmt.Sprintf(format, args...))
}
