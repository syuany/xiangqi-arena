package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/shop"
)

func main() {
	cfg := config.LoadFromEnv()

	var opts []shop.Option
	var rdb *redis.Client
	if cfg.RedisAddr != "" {
		candidate := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
		pingCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		if err := candidate.Ping(pingCtx).Err(); err == nil {
			rdb = candidate
			opts = append(opts, shop.WithLocker(shop.NewRedisLocker(rdb)), shop.WithRedisCache(rdb))
			log.Printf("[shop] connected to Redis distributed locker & skin cache (%s)", cfg.RedisAddr)
		} else {
			_ = candidate.Close()
			log.Printf("[shop] Redis unavailable (%s), falling back to in-memory locker", cfg.RedisAddr)
		}
		cancel()
	}
	if rdb != nil {
		defer func() { _ = rdb.Close() }()
	}

	shopSvc := shop.NewService(opts...)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/shop/skins", func(w http.ResponseWriter, r *http.Request) {
		uid, err := strconv.ParseInt(r.URL.Query().Get("uid"), 10, 64)
		if err != nil || uid <= 0 {
			http.Error(w, "invalid uid", http.StatusBadRequest)
			return
		}
		points, items, listErr := shopSvc.ListSkins(r.Context(), uid, shop.CategoryUnspecified)
		if listErr != nil {
			http.Error(w, listErr.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"current_points": points,
			"items":          items,
		})
	})

	srv := &http.Server{
		Addr:              cfg.ShopAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("[shop] listening on %s", cfg.ShopAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[shop] listen error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Println("[shop] stopped")
}
