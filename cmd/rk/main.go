package main

import (
	"context"
	"os"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
)

func main() {
	ctx := logger.SetContext(context.Background(), logger.NewWithOptions(logger.Options{Writer: os.Stderr}))
	if err := Command.ExecuteContext(ctx); err != nil {
		errCtx := Command.Context()
		if errCtx == nil {
			errCtx = ctx
		}
		logger.FromContext(errCtx).Error("Command execution failed", "error", err)
		os.Exit(1)
	}
}
