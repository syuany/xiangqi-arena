package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
)

func main() {
	cfg := config.LoadFromEnv()
	fallback := time.Duration(cfg.BotFallbackMs) * time.Millisecond
	pool := match.NewPool(match.WithBotFallbackAfter(fallback))
	battleClient := rpc.NewBattleClient(cfg.BattleGRPC)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("[match] started (addr=%s, battle gRPC=%s, bot_fallback=%v)",
		cfg.MatchAddr, battleClient.Target(), fallback)

	go pool.RunLoop(ctx, func(res match.Result) {
		log.Printf("[match] matched room=%s match=%s red=%d(%s) black=%d(%s, bot=%v)",
			res.RoomID, res.MatchID, res.RedUID, res.RedNickname, res.BlackUID, res.BlackNickname, res.BlackIsBot)
	})

	<-ctx.Done()
	log.Println("[match] stopped")
}
