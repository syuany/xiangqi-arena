package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
)

func main() {
	cfg := config.LoadFromEnv()
	pool := match.NewPool()
	battleClient := rpc.NewBattleClient(cfg.BattleGRPC)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("[match] started (addr=%s, battle gRPC=%s)", cfg.MatchAddr, battleClient.Target())

	go pool.RunLoop(ctx, func(res match.MatchResult) {
		log.Printf("[match] matched room=%s red=%d black=%d (bot=%v)",
			res.RoomID, res.RedUID, res.BlackUID, res.BlackIsBot)
		// TODO: 调用 C++ BattleService.CreateRoom 并通过 Redis/gRPC 通知 Gateway 下发 MatchFoundNotify
	})

	<-ctx.Done()
	log.Println("[match] stopped")
}
