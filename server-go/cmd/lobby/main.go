package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/lobby"
)

func main() {
	cfg := config.LoadFromEnv()
	tokens := lobby.NewTokenManager(cfg.JWTSecret, lobby.DefaultTokenTTL)
	users := lobby.NewUserStore()
	chatSvc := lobby.NewChatService()
	leaderboard := lobby.NewMemoryLeaderboard()
	_, _, _, _ = tokens, users, chatSvc, leaderboard

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("[lobby] started (addr=%s, redis=%s)", cfg.LobbyAddr, cfg.RedisAddr)

	<-ctx.Done()
	log.Println("[lobby] stopped")
}
