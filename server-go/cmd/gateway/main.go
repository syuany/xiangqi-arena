package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/gateway"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

func main() {
	cfg := config.LoadFromEnv()
	hub := gateway.NewHub()
	router := gateway.NewRouter()

	var (
		battleBackend rpc.BattleBackend
		aiBackend     rpc.AIBackend
	)
	if strings.EqualFold(cfg.BattleBackend, "grpc") {
		battleBackend = rpc.NewGRPCBattleClient(cfg.BattleGRPC)
		aiClient := rpc.NewGRPCAIClient(cfg.AIGRPC)
		aiBackend = aiClient
		defer func() {
			_ = aiClient.Close()
		}()
	} else {
		bridgeClient, err := rpc.NewSubprocessBattleClient(cfg.BattleBridgeBin)
		if err != nil {
			log.Fatalf("[gateway] failed to start C++ battle_bridge: %v (set BATTLE_BRIDGE_BIN or build server-cpp first)", err)
		}
		battleBackend = bridgeClient
		aiBackend = bridgeClient
	}
	defer func() {
		_ = battleBackend.Close()
	}()

	fallback := time.Duration(cfg.BotFallbackMs) * time.Millisecond
	if fallback <= 0 {
		fallback = match.DefaultBotFallbackAfter
	}
	pool := match.NewPool(match.WithBotFallbackAfter(fallback))
	shopSvc := shop.NewService()

	gwServer := gateway.NewServer(
		hub,
		router,
		battleBackend,
		gateway.WithAIBackend(aiBackend),
		gateway.WithShopService(shopSvc),
		gateway.WithJWTSecret(cfg.JWTSecret),
		gateway.WithMatchPool(pool),
		gateway.WithEstimatedWaitSec(int32(fallback/time.Second)),
	)
	defer gwServer.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gwServer.ServeWS)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	if cfg.StaticDir != "" {
		log.Printf("[gateway] serving H5 static assets from %s on /", cfg.StaticDir)
		mux.Handle("/", http.FileServer(http.Dir(cfg.StaticDir)))
	}

	srv := &http.Server{
		Addr:              cfg.GatewayAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("[gateway] listening on %s (backend=%s, online=%d)",
			cfg.GatewayAddr, battleBackend.Target(), hub.OnlineCount())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[gateway] listen error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("[gateway] shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
