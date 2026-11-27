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
	chatSvc := lobby.NewChatService()
	_ = chatSvc

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// TODO:
	// 1. 提供登录/注册 JWT 接口与 ELO 排行榜（Redis ZSET）
	// 2. 启动 Redis Pub/Sub 聊天订阅转发
	// 3. 启动 Redis Stream (stream:ai_review) 异步大模型复盘 Worker
	log.Printf("[lobby] started (addr=%s, redis=%s)", cfg.LobbyAddr, cfg.RedisAddr)

	<-ctx.Done()
	log.Println("[lobby] stopped")
}
