package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Logger wraps multiple slog.Logger instances for different purposes.
type Logger struct {
	main *slog.Logger // writes to info.log + error.log
	ws   *slog.Logger // writes to ws.log
}

// globalLogger is the package-level logger instance.
var globalLogger *Logger

// Init initializes the global logger. Call this once at service startup.
// Returns a cleanup function to close log files.
func Init(level, logDir string) func() {
	l, cleanup := BuildLogger(level, logDir)
	globalLogger = l
	slog.SetDefault(l.main)
	return cleanup
}

// Default returns the global Logger instance.
// Panics if Init has not been called.
func Default() *Logger {
	if globalLogger == nil {
		panic("logger: Init must be called before using Default()")
	}
	return globalLogger
}

// Package-level logging functions that use the global logger.
// If Init has not been called, these functions fall back to slog.Default().

func Debug(msg string, args ...any) {
	if globalLogger != nil {
		globalLogger.Debug(msg, args...)
	} else {
		slog.Default().Debug(msg, args...)
	}
}

func Info(msg string, args ...any) {
	if globalLogger != nil {
		globalLogger.Info(msg, args...)
	} else {
		slog.Default().Info(msg, args...)
	}
}

func Warn(msg string, args ...any) {
	if globalLogger != nil {
		globalLogger.Warn(msg, args...)
	} else {
		slog.Default().Warn(msg, args...)
	}
}

func Error(msg string, args ...any) {
	if globalLogger != nil {
		globalLogger.Error(msg, args...)
	} else {
		slog.Default().Error(msg, args...)
	}
}

func WS(msg string, args ...any) {
	if globalLogger != nil {
		globalLogger.WS(msg, args...)
	}
	// WS is no-op before Init, since there's no file to write to
}

func With(args ...any) *Logger {
	if globalLogger != nil {
		return globalLogger.With(args...)
	}
	return nil
}

// BuildLogger creates a new Logger that writes to info.log, error.log, and ws.log in the specified directory.
// It returns the configured Logger and a cleanup function to close log files.
// Note: This logger does NOT write to stdout.
func BuildLogger(level string, logDir string) (*Logger, func()) {
	if err := os.MkdirAll(logDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create log directory: %v\n", err)
	}

	configLevel := parseLevel(level)

	// 1. Setup Info Log (contains everything >= configLevel)
	infoPath := filepath.Join(logDir, "info.log")
	infoFile, err := os.OpenFile(infoPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open info log: %v\n", err)
	}

	// 2. Setup Error Log (contains only >= ERROR)
	errorPath := filepath.Join(logDir, "error.log")
	errorFile, err := os.OpenFile(errorPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open error log: %v\n", err)
	}

	// 3. Setup WS Log
	wsPath := filepath.Join(logDir, "ws.log")
	wsFile, err := os.OpenFile(wsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open ws log: %v\n", err)
	}

	// Cleanup function
	cleanup := func() {
		if infoFile != nil {
			infoFile.Close()
		}
		if errorFile != nil {
			errorFile.Close()
		}
		if wsFile != nil {
			wsFile.Close()
		}
	}

	// Build main logger handlers
	handlers := []slog.Handler{}

	// Handler 1: Info File (Text format, full level)
	if infoFile != nil {
		handlers = append(handlers, slog.NewTextHandler(infoFile, &slog.HandlerOptions{
			Level: configLevel,
		}))
	}

	// Handler 2: Error File (Text format, ERROR only, with source)
	if errorFile != nil {
		handlers = append(handlers, slog.NewTextHandler(errorFile, &slog.HandlerOptions{
			Level:     slog.LevelError,
			AddSource: true,
		}))
	}

	var mainHandler slog.Handler
	if len(handlers) > 0 {
		mainHandler = &FanoutHandler{handlers: handlers}
	} else {
		mainHandler = slog.NewTextHandler(io.Discard, nil)
	}

	// Build ws logger
	var wsHandler slog.Handler
	if wsFile != nil {
		wsHandler = slog.NewTextHandler(wsFile, &slog.HandlerOptions{
			Level: slog.LevelDebug, // capture all levels
		})
	} else {
		wsHandler = slog.NewTextHandler(io.Discard, nil)
	}

	return &Logger{
		main: slog.New(mainHandler),
		ws:   slog.New(wsHandler),
	}, cleanup
}

// Debug logs at DEBUG level to main logger.
func (l *Logger) Debug(msg string, args ...any) {
	l.main.Debug(msg, args...)
}

// Info logs at INFO level to main logger.
func (l *Logger) Info(msg string, args ...any) {
	l.main.Info(msg, args...)
}

// Warn logs at WARN level to main logger.
func (l *Logger) Warn(msg string, args ...any) {
	l.main.Warn(msg, args...)
}

// Error logs at ERROR level to main logger.
func (l *Logger) Error(msg string, args ...any) {
	l.main.Error(msg, args...)
}

// With returns a new Logger with the given attributes added to the main logger.
func (l *Logger) With(args ...any) *Logger {
	return &Logger{
		main: l.main.With(args...),
		ws:   l.ws,
	}
}

// WS logs a message to ws.log (no level distinction).
func (l *Logger) WS(msg string, args ...any) {
	l.ws.Info(msg, args...)
}

// Slog returns the underlying main *slog.Logger for compatibility with slog.SetDefault.
func (l *Logger) Slog() *slog.Logger {
	return l.main
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// FanoutHandler broadcasts records to multiple handlers.
type FanoutHandler struct {
	handlers []slog.Handler
}

func (h *FanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *FanoutHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, r.Level) {
			if err := handler.Handle(ctx, r); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("multiple errors: %v", errs)
	}
	return nil
}

func (h *FanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	handlers := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		handlers[i] = handler.WithAttrs(attrs)
	}
	return &FanoutHandler{handlers: handlers}
}

func (h *FanoutHandler) WithGroup(name string) slog.Handler {
	handlers := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		handlers[i] = handler.WithGroup(name)
	}
	return &FanoutHandler{handlers: handlers}
}
