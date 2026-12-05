package server

import (
	"fmt"
	"log/slog"
	"net/http"

	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/database"
	"school-money-posix/backend/internal/database/user"

	"github.com/gin-gonic/gin"
)

func Run(cfg *config.Config) error {
	db, err := database.NewPostgres(cfg.Database)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	slog.Info("connected to database", "host", cfg.Database.Host, "port", cfg.Database.Port, "name", cfg.Database.Name)

	userRepo := user.NewUserRepository(db)

	r := gin.Default()

	r.GET("/ping", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{
			"message": "pong",
		})
	})

	addr := cfg.Server.Addr()
	slog.Info("starting server", "addr", addr)
	if err := r.Run(addr); err != nil {
		return fmt.Errorf("api server: %w", err)
	}
	return nil
}
