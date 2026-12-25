package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"school-money-posix/backend/internal/cache"
	"school-money-posix/backend/internal/cache/token"
	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/database"
	"school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/database/child"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/pubsub/memory"
	adminHandlers "school-money-posix/backend/internal/server/handlers/admin"
	"school-money-posix/backend/internal/server/handlers/auth"
	"school-money-posix/backend/internal/server/handlers/children"
	"school-money-posix/backend/internal/server/handlers/classes"
	"school-money-posix/backend/internal/server/handlers/conversations"
	"school-money-posix/backend/internal/server/handlers/fundraisers"
	"school-money-posix/backend/internal/server/handlers/reports"
	"school-money-posix/backend/internal/server/handlers/users"
	walletHandlers "school-money-posix/backend/internal/server/handlers/wallet"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage/seaweedfs"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func Run(cfg *config.Config) error {
	db, err := database.NewPostgres(cfg.Database)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	slog.Info("connected to database", "host", cfg.Database.Host, "port", cfg.Database.Port, "name", cfg.Database.Name)

	rdb, err := cache.NewRedis(context.Background(), cfg.Redis)
	if err != nil {
		return fmt.Errorf("connect to redis: %w", err)
	}
	defer rdb.Close()
	slog.Info("connected to redis", "addr", cfg.Redis.Addr())

	userRepo := user.NewUserRepository(db)
	if err := database.EnsureAdmin(context.Background(), userRepo, cfg.Admin); err != nil {
		return fmt.Errorf("ensure admin: %w", err)
	}

	store, err := seaweedfs.New(context.Background(), cfg.Storage)
	if err != nil {
		return fmt.Errorf("connect to storage: %w", err)
	}
	slog.Info("connected to storage", "endpoint", cfg.Storage.Endpoint, "publicEndpoint", cfg.Storage.PublicEndpoint)

	refreshTokenRepo := token.NewRefreshTokenRepository(rdb, cfg.Auth.RefreshTokenTTL)
	jwtManager := util.NewJWTManager([]byte(cfg.Auth.AccessTokenSecret), cfg.Auth.AccessTokenTTL)
	adminRepo := admin.NewAdminRepository(db)
	authHandler := auth.NewHandler(userRepo, adminRepo, store, refreshTokenRepo, jwtManager, cfg.Auth)
	usersHandler := users.NewHandler(userRepo, store)
	childRepo := child.NewChildRepository(db)
	childrenHandler := children.NewHandler(childRepo, userRepo, store)
	classRepo := class.NewClassRepository(db)
	classesHandler := classes.NewHandler(classRepo, childRepo, store)
	walletRepo := wallet.NewWalletRepository(db)
	walletHandler := walletHandlers.NewHandler(walletRepo)
	conversationsHandler := conversations.NewHandler(
		conversation.NewConversationRepository(db),
		store,
		memory.NewPubSub(),
		cfg.Server.FrontendOrigin,
	)
	fundraiserRepo := fundraiser.NewFundraiserRepository(db)
	fundraisersHandler := fundraisers.NewHandler(fundraiserRepo, classRepo, store)
	reportsHandler := reports.NewHandler(report.NewReportRepository(db), time.Now)
	adminHandler := adminHandlers.NewHandler(adminRepo, store)

	r := gin.Default()

	r.GET("/ping", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{
			"message": "pong",
		})
	})

	r.StaticFile("/openapi.json", "docs/swagger.json")
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, ginSwagger.URL("/openapi.json")))

	authHandler.RegisterRoutes(r)

	protected := r.Group("/", middleware.Auth(jwtManager), middleware.NotBlocked(adminRepo))
	usersHandler.RegisterRoutes(protected)
	childrenHandler.RegisterRoutes(protected)
	classesHandler.RegisterRoutes(protected)
	walletHandler.RegisterRoutes(protected)
	conversationsHandler.RegisterRoutes(protected)
	fundraisersHandler.RegisterRoutes(protected)
	reportsHandler.RegisterRoutes(protected)
	adminHandler.RegisterRoutes(protected)

	addr := cfg.Server.Addr()
	slog.Info("starting server", "addr", addr)
	if err := r.Run(addr); err != nil {
		return fmt.Errorf("api server: %w", err)
	}
	return nil
}
