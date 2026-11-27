package main

import (
	"context"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/logging"
)

func main() {
	logger := logging.New("lobby")
	defer func() { _ = logger.Sync() }()

	cfg := config.LoadFromEnv()
	tokens := lobby.NewTokenManager(cfg.JWTSecret, lobby.DefaultTokenTTL)
	users := lobby.NewUserStore()
	chatSvc := lobby.NewChatService()
	leaderboard := lobby.NewMemoryLeaderboard()
	_, _, _, _ = tokens, users, chatSvc, leaderboard

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("lobby service started",
		zap.String("addr", cfg.LobbyAddr),
		zap.String("redis", cfg.RedisAddr),
	)

	<-ctx.Done()
	logger.Info("lobby service stopped")
}
