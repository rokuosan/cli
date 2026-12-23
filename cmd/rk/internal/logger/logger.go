package logger

import (
	"context"
	"log/slog"
	"os"
)

type contextKey struct{}

func NewLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, nil))
}

func SetContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, &contextKey{}, logger)
}

func FromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(&contextKey{}).(*slog.Logger); ok {
		return logger
	}
	logger := NewLogger()
	logger.Debug("Logger not found in context, using default logger")
	return logger
}
