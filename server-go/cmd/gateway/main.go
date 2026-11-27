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
	"xiangqi-arena/internal/replay"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

func main() {
	cfg := config.LoadFromEnv()
	hub := gateway.NewHub()
	router := gateway.NewRouter()

	var (
		battleBackend rpc.BattleBackend
		fallbackAI    rpc.AIBackend
		aiBackend     rpc.AIBackend
		aiClosers     []func() error
	)
	if strings.EqualFold(cfg.BattleBackend, "grpc") {
		battleBackend = rpc.NewGRPCBattleClient(cfg.BattleGRPC)
		grpcAI := rpc.NewGRPCAIClient(cfg.AIGRPC)
		fallbackAI = grpcAI
		aiClosers = append(aiClosers, grpcAI.Close)
	} else {
		bridgeClient, err := rpc.NewSubprocessBattleClient(cfg.BattleBridgeBin)
		if err != nil {
			log.Fatalf("[gateway] failed to start C++ battle_bridge: %v (set BATTLE_BRIDGE_BIN or build server-cpp first)", err)
		}
		battleBackend = bridgeClient
		fallbackAI = bridgeClient
	}
	defer func() {
		_ = battleBackend.Close()
		for _, fn := range aiClosers {
			_ = fn()
		}
	}()

	switch strings.ToLower(strings.TrimSpace(cfg.AIBackend)) {
	case "", "pikafish":
		pikafishBin := cfg.PikafishBin
		if pikafishBin == "" {
			pikafishBin = rpc.DefaultPikafishBinary()
		}
		if pikafishBin != "" {
			pikaClient, err := rpc.NewPikafishAIClient(pikafishBin)
			if err != nil {
				log.Printf("[gateway] WARN: failed to start Pikafish AI (%s): %v; falling back to %s",
					pikafishBin, err, fallbackAI.Target())
				aiBackend = fallbackAI
			} else {
				log.Printf("[gateway] AI engine enabled: %s", pikaClient.Target())
				aiBackend = pikaClient
				aiClosers = append(aiClosers, pikaClient.Close)
			}
		} else {
			log.Printf("[gateway] INFO: PikaJieQi binary not found (set PIKAFISH_BIN or run scripts/build_pikafish_jieqi.sh); falling back to %s",
				fallbackAI.Target())
			aiBackend = fallbackAI
		}
	case "grpc":
		if strings.EqualFold(cfg.BattleBackend, "grpc") && fallbackAI != nil {
			aiBackend = fallbackAI
		} else {
			grpcAI := rpc.NewGRPCAIClient(cfg.AIGRPC)
			aiBackend = grpcAI
			aiClosers = append(aiClosers, grpcAI.Close)
		}
	default:
		aiBackend = fallbackAI
	}

	replayRecorder, err := replay.NewRecorder(cfg.ReplayDir)
	if err != nil {
		log.Fatalf("[gateway] failed to initialize replay recorder (%q): %v", cfg.ReplayDir, err)
	}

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
		gateway.WithReplayRecorder(replayRecorder),
		gateway.WithJWTSecret(cfg.JWTSecret),
		gateway.WithMatchPool(pool),
		gateway.WithEstimatedWaitSec(int32(fallback/time.Second)),
	)
	defer gwServer.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gwServer.ServeWS)
	mux.HandleFunc("/api/replays", gwServer.ServeReplays)
	mux.HandleFunc("/api/replays/", gwServer.ServeReplays)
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
		log.Printf("[gateway] listening on %s (battle=%s, ai=%s, replay_dir=%q, online=%d)",
			cfg.GatewayAddr, battleBackend.Target(), aiBackend.Target(), cfg.ReplayDir, hub.OnlineCount())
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
