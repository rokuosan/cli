package logger

import (
	"context"
	"io"
	"log/slog"
	"os"

	"golang.org/x/term"
)

type contextKey struct{}

// Options configures logger creation.
type Options struct {
	Writer  io.Writer // defaults to os.Stderr if nil
	Verbose bool      // LevelDebug when true, LevelInfo when false
	JSON    *bool     // if nil, auto-detect from Writer: non-TTY -> true (JSONHandler), TTY -> false (TextHandler)
}

// IsTerminal reports whether w is a terminal (TTY).
// It returns false for non-file writers such as *bytes.Buffer or pipes.
func IsTerminal(w io.Writer) bool {
	if f, ok := w.(interface{ Fd() uintptr }); ok {
		return term.IsTerminal(int(f.Fd()))
	}
	return false
}

// NewWithOptions creates a *slog.Logger configured according to opts.
func NewWithOptions(opts Options) *slog.Logger {
	w := opts.Writer
	if w == nil {
		w = os.Stderr
	}

	level := slog.LevelInfo
	if opts.Verbose {
		level = slog.LevelDebug
	}

	useJSON := !IsTerminal(w)
	if opts.JSON != nil {
		useJSON = *opts.JSON
	}

	handlerOpts := &slog.HandlerOptions{Level: level}
	if useJSON {
		return slog.New(slog.NewJSONHandler(w, handlerOpts))
	}
	return slog.New(slog.NewTextHandler(w, handlerOpts))
}

func NewLogger() *slog.Logger {
	return NewWithOptions(Options{})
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
