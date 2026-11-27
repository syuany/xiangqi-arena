package main

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/logging"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
)

func main() {
	logger := logging.New("match")
	defer func() { _ = logger.Sync() }()

	cfg := config.LoadFromEnv()
	fallback := time.Duration(cfg.BotFallbackMs) * time.Millisecond
	pool := match.NewPool(match.WithBotFallbackAfter(fallback))
	battleClient := rpc.NewBattleClient(cfg.BattleGRPC)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("match service started",
		zap.String("addr", cfg.MatchAddr),
		zap.String("battle_grpc", battleClient.Target()),
		zap.Duration("bot_fallback", fallback),
	)

	go pool.RunLoop(ctx, func(res match.Result) {
		logger.Info("match formed",
			zap.String("room_id", res.RoomID),
			zap.String("match_id", res.MatchID),
			zap.Int64("red_uid", res.RedUID),
			zap.String("red_nickname", res.RedNickname),
			zap.Int64("black_uid", res.BlackUID),
			zap.String("black_nickname", res.BlackNickname),
			zap.Bool("black_is_bot", res.BlackIsBot),
		)
	})

	<-ctx.Done()
	logger.Info("match service stopped")
}
