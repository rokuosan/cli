package main

import (
	"context"
	"os"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
)

func main() {
	ctx := logger.SetContext(context.Background(), logger.NewLogger())
	if err := Command.ExecuteContext(ctx); err != nil {
		logger.FromContext(ctx).Error("Command execution failed", "error", err)
		os.Exit(1)
	}
}
