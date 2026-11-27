package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/shop"
)

func main() {
	cfg := config.LoadFromEnv()
	shopSvc := shop.NewService()
	_ = shopSvc

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// TODO:
	// 1. 初始化 MySQL 连接池与 Redis 客户端
	// 2. 提供积分查询、商城列表、皮肤幂等兑换、皮肤装备接口
	// 3. 消费对局结算事件，幂等更新积分钱包与 ELO
	log.Printf("[shop] started (addr=%s, redis=%s)", cfg.ShopAddr, cfg.RedisAddr)

	<-ctx.Done()
	log.Println("[shop] stopped")
}
