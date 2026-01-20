package logger

import (
	"fmt"
	"log/slog"
	"strings"
)

// LoggerInterface 定义日志接口
type LoggerInterface interface {
	Debug(msg string, keysAndValues ...interface{})
	Info(msg string, keysAndValues ...interface{})
	Error(msg string, keysAndValues ...interface{})
	Warn(msg string, keysAndValues ...interface{})
	Debugf(format string, args ...interface{})
	Infof(format string, args ...interface{})
	Errorf(format string, args ...interface{})
	Slowf(format string, args ...interface{})
}

// Logger 包装了标准库的 slog.Logger，提供更友好的结构化日志格式
type Logger struct {
	inner *slog.Logger
}

// Debug 输出 Debug 级别日志，自动格式化键值对
func (l *Logger) Debug(msg string, keysAndValues ...interface{}) {
	formattedMsg := formatKeyValuePairs(msg, keysAndValues...)
	l.inner.Debug(formattedMsg)
}

// Info 输出 Info 级别日志，自动格式化键值对
func (l *Logger) Info(msg string, keysAndValues ...interface{}) {
	formattedMsg := formatKeyValuePairs(msg, keysAndValues...)
	l.inner.Info(formattedMsg)
}

// Warn 输出 Warn 级别日志，自动格式化键值对
func (l *Logger) Warn(msg string, keysAndValues ...interface{}) {
	formattedMsg := formatKeyValuePairs(msg, keysAndValues...)
	l.inner.Warn(formattedMsg)
}

// Error 输出 Error 级别日志，自动格式化键值对
func (l *Logger) Error(msg string, keysAndValues ...interface{}) {
	formattedMsg := formatKeyValuePairs(msg, keysAndValues...)
	l.inner.Error(formattedMsg)
}

// Debugf 使用格式化字符串输出 Debug 日志（兼容原有代码）
func (l *Logger) Debugf(format string, args ...interface{}) {
	l.inner.Debug(fmt.Sprintf(format, args...))
}

// Infof 使用格式化字符串输出 Info 日志（兼容原有代码）
func (l *Logger) Infof(format string, args ...interface{}) {
	l.inner.Info(fmt.Sprintf(format, args...))
}

// Errorf 使用格式化字符串输出 Error 日志（兼容原有代码）
func (l *Logger) Errorf(format string, args ...interface{}) {
	l.inner.Error(fmt.Sprintf(format, args...))
}

// Slowf 使用格式化字符串输出 Slow 日志（兼容原有代码，映射为 Warn）
func (l *Logger) Slowf(format string, args ...interface{}) {
	l.inner.Warn(fmt.Sprintf("[slow] "+format, args...))
}

// formatKeyValuePairs 将键值对格式化为易读的字符串
// 输出格式：message | key1=value1 | key2=value2 | ...
func formatKeyValuePairs(msg string, keysAndValues ...interface{}) string {
	if len(keysAndValues) == 0 {
		return msg
	}

	// 确保参数成对出现
	if len(keysAndValues)%2 != 0 {
		keysAndValues = append(keysAndValues, "MISSING_VALUE")
	}

	var parts []string

	// 首先添加主要消息
	parts = append(parts, msg)

	// 然后添加格式化的键值对
	for i := 0; i < len(keysAndValues); i += 2 {
		key := fmt.Sprintf("%v", keysAndValues[i])
		value := fmt.Sprintf("%v", keysAndValues[i+1])

		// 对数值类型进行格式化处理
		switch v := keysAndValues[i+1].(type) {
		case float64:
			if v == float64(int64(v)) {
				// 整数部分，不显示小数点
				parts = append(parts, fmt.Sprintf("%s=%.0f", key, v))
			} else {
				// 有小数部分，保留6位小数
				parts = append(parts, fmt.Sprintf("%s=%.16f", key, v))
			}
		case float32:
			if v == float32(int32(v)) {
				parts = append(parts, fmt.Sprintf("%s=%.0f", key, v))
			} else {
				parts = append(parts, fmt.Sprintf("%s=%.16f", key, v))
			}
		default:
			parts = append(parts, fmt.Sprintf("%s=%s", key, value))
		}
	}

	return strings.Join(parts, " | ")
}
