package api

import (
	"log/slog"
	"os"

	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/server"
)

func Run() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	if err := server.Run(cfg); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
