package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/gateway"
	"xiangqi-arena/internal/rpc"
)

func main() {
	cfg := config.LoadFromEnv()
	hub := gateway.NewHub()
	router := gateway.NewRouter()
	battleClient := rpc.NewBattleClient(cfg.BattleGRPC)

	// TODO:
	// 1. 注册 WebSocket 升级路由 /ws（引入 gorilla/websocket）
	// 2. 注册 CmdId 路由（Login / Heartbeat / Match / Move / Chat / Shop）
	// 3. 订阅 C++ BattleService.StreamRoomEvents，推送超时判负与 AI 落子广播
	// 4. 暴露 /metrics (Prometheus) 与 /debug/pprof
	_ = router

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              cfg.GatewayAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("[gateway] listening on %s (battle gRPC=%s, online=%d)",
			cfg.GatewayAddr, battleClient.Target(), hub.OnlineCount())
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
