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

// BuildLogger creates a new logger that writes to info.log and error.log in the specified directory.
// It returns the configured logger and a cleanup function to close log files.
// Note: This logger does NOT write to stdout.
func BuildLogger(level string, logDir string) (*slog.Logger, func()) {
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

	// Cleanup function
	cleanup := func() {
		if infoFile != nil {
			infoFile.Close()
		}
		if errorFile != nil {
			errorFile.Close()
		}
	}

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

	// Combine handlers
	// If no handlers (e.g. file open failed), it will essentially be a no-op logger or fallback if we wanted.
	// But standard slog behavior with empty handler might be undefined or panic?
	// slog.New expects a handler.
	var handler slog.Handler
	if len(handlers) > 0 {
		handler = &FanoutHandler{handlers: handlers}
	} else {
		// Fallback to discard if nothing works, or stdout if critical failure?
		// User requested NO stdout.
		handler = slog.NewTextHandler(io.Discard, nil)
	}

	return slog.New(handler), cleanup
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

// BuildWSLogger creates a logger specifically for WebSocket messages.
// It writes to ws.log in the specified directory.
// Returns the configured logger and a cleanup function to close the log file.
func BuildWSLogger(level string, logDir string) (*slog.Logger, func()) {
	if err := os.MkdirAll(logDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create log directory: %v\n", err)
	}

	configLevel := parseLevel(level)

	wsPath := filepath.Join(logDir, "ws.log")
	wsFile, err := os.OpenFile(wsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open ws log: %v\n", err)
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}

	cleanup := func() {
		if wsFile != nil {
			wsFile.Close()
		}
	}

	handler := slog.NewTextHandler(wsFile, &slog.HandlerOptions{
		Level: configLevel,
	})

	return slog.New(handler), cleanup
}
