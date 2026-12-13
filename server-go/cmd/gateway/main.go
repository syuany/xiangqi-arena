package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/gateway"
	"xiangqi-arena/internal/logging"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/metrics"
	"xiangqi-arena/internal/replay"
	"xiangqi-arena/internal/rpc"
)

func main() {
	logger := logging.New("gateway")
	defer func() { _ = logger.Sync() }()

	cfg := config.LoadFromEnv()
	hub := gateway.NewHub()
	router := gateway.NewRouter()
	appMetrics := metrics.Default()

	var (
		battleBackend rpc.BattleBackend
		aiBackend     rpc.AIBackend
		aiClosers     []func() error
	)
	if strings.EqualFold(cfg.BattleBackend, "grpc") {
		battleBackend = rpc.NewGRPCBattleClient(cfg.BattleGRPC)
	} else {
		bridgeClient, err := rpc.NewSubprocessBattleClient(cfg.BattleBridgeBin)
		if err != nil {
			logger.Fatal("failed to start C++ battle_bridge (set BATTLE_BRIDGE_BIN or build server-cpp first)",
				zap.String("bin", cfg.BattleBridgeBin),
				zap.Error(err),
			)
		}
		battleBackend = bridgeClient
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
			var poolOpts []rpc.AIWorkerPoolOption
			if cfg.AIQueueSize > 0 {
				poolOpts = append(poolOpts, rpc.WithPoolQueueSize(cfg.AIQueueSize))
			}
			pikaPool, err := rpc.NewPikafishPool(pikafishBin, cfg.AIWorkers, nil, poolOpts...)
			if err != nil {
				logger.Warn("failed to start Pikafish AI pool; falling back to built-in bot strategy",
					zap.String("pikafish_bin", pikafishBin),
					zap.Error(err),
				)
			} else {
				logger.Info("AI worker pool enabled",
					zap.String("target", pikaPool.Target()),
					zap.Int("workers", pikaPool.Stats().Workers),
					zap.Int("max_queue", pikaPool.Stats().MaxQueue),
				)
				aiBackend = pikaPool
				aiClosers = append(aiClosers, pikaPool.Close)
			}
		} else {
			logger.Info("PikaJieQi binary not found (set PIKAFISH_BIN or run scripts/build_pikafish_jieqi.sh); using built-in fallback")
		}
	default:
		logger.Warn("unknown AI_BACKEND configured; using built-in fallback",
			zap.String("ai_backend", cfg.AIBackend),
		)
	}

	replayRecorder, err := replay.NewRecorder(cfg.ReplayDir)
	if err != nil {
		logger.Fatal("failed to initialize replay recorder",
			zap.String("replay_dir", cfg.ReplayDir),
			zap.Error(err),
		)
	}
	replayRecorder.EnableAsyncPersist()
	defer func() { _ = replayRecorder.Close() }()

	fallback := time.Duration(cfg.BotFallbackMs) * time.Millisecond
	if fallback <= 0 {
		fallback = match.DefaultBotFallbackAfter
	}
	pool := match.NewPool(match.WithBotFallbackAfter(fallback))

	infra := wireInfra(cfg, logger)
	defer infra.Close()

	gwServer := gateway.NewServer(
		hub,
		router,
		battleBackend,
		gateway.WithAIBackend(aiBackend),
		gateway.WithUserStore(infra.userStore),
		gateway.WithShopService(infra.shopSvc),
		gateway.WithLeaderboard(infra.leaderboard),
		gateway.WithChatService(infra.chatSvc),
		gateway.WithDevAccounts(cfg.DevAccounts...),
		gateway.WithDataDir(cfg.DataDir),
		gateway.WithGiftCode(cfg.GiftCode),
		gateway.WithReplayRecorder(replayRecorder),
		gateway.WithJWTSecret(cfg.JWTSecret),
		gateway.WithMatchPool(pool),
		gateway.WithEstimatedWaitSec(int32(fallback/time.Second)),
		gateway.WithLogger(logger),
		gateway.WithMetrics(appMetrics),
	)
	defer gwServer.Shutdown()

	wallpaperHandler := gateway.NewWallpaperHandler(
		gateway.WithWallpaperLogger(logger),
		gateway.WithWallpaperDataDir(cfg.DataDir),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gwServer.ServeWS)
	mux.HandleFunc("/api/auth/captcha", gwServer.ServeAuthCaptcha)
	mux.HandleFunc("/api/auth/register", gwServer.ServeAuthRegister)
	mux.HandleFunc("/api/auth/login", gwServer.ServeAuthLogin)
	mux.HandleFunc("/api/auth/upgrade-guest", gwServer.ServeAuthUpgradeGuest)
	mux.HandleFunc("/api/replays", gwServer.ServeReplays)
	mux.HandleFunc("/api/replays/", gwServer.ServeReplays)
	mux.HandleFunc("/api/wallpapers", wallpaperHandler.ServeWallpapers)
	mux.HandleFunc("/api/wallpapers/image", wallpaperHandler.ServeWallpaperImage)
	mux.HandleFunc("/api/wallpapers/download", wallpaperHandler.ServeWallpaperDownload)
	mux.HandleFunc("/api/wallpapers/favorites", gwServer.ServeWallpaperFavorites)
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	if cfg.StaticDir != "" {
		logger.Info("serving H5 static assets", zap.String("static_dir", cfg.StaticDir))
		mux.Handle("/", newStaticFileHandler(cfg.StaticDir))
	}

	srv := &http.Server{
		Addr:              cfg.GatewayAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	var metricsSrv *http.Server
	if cfg.MetricsAddr != "" && cfg.MetricsAddr != cfg.GatewayAddr {
		metricsMux := http.NewServeMux()
		metricsMux.Handle("/metrics", promhttp.Handler())
		metricsSrv = &http.Server{
			Addr:              cfg.MetricsAddr,
			Handler:           metricsMux,
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			logger.Info("metrics endpoint listening", zap.String("addr", cfg.MetricsAddr))
			if err := metricsSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				logger.Error("metrics server error", zap.String("addr", cfg.MetricsAddr), zap.Error(err))
			}
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopBingRefresher := wallpaperHandler.StartBingArchiveRefresher(ctx)
	defer stopBingRefresher()

	aiTarget := "builtin-fallback"
	if aiBackend != nil {
		aiTarget = aiBackend.Target()
	}

	go func() {
		logger.Info("gateway listening",
			zap.String("addr", cfg.GatewayAddr),
			zap.String("battle", battleBackend.Target()),
			zap.String("ai", aiTarget),
			zap.String("data_dir", cfg.DataDir),
			zap.Strings("dev_accounts", cfg.DevAccounts),
			zap.String("replay_dir", cfg.ReplayDir),
			zap.Int("online", hub.OnlineCount()),
		)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("gateway listen error", zap.Error(err))
		}
	}()

	<-ctx.Done()
	logger.Info("gateway shutting down gracefully")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(shutdownCtx)
	}
}

// newStaticFileHandler wraps http.FileServer with tiered Cache-Control headers
// and SPA history fallback (e.g. /room/123456 -> /index.html):
// HTML/version.json never cache, Vite hashed bundles and content-hash versioned
// (?v=...) skin/sound/avatar assets cache immutably, while unversioned fixed-path
// assets fall back to ETag/Last-Modified revalidation (no-cache).
func newStaticFileHandler(staticDir string) http.Handler {
	fs := http.FileServer(http.Dir(staticDir))
	indexPath := filepath.Join(staticDir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleaned := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		if cleaned != "/" && path.Ext(cleaned) == "" {
			fullPath := filepath.Join(staticDir, filepath.FromSlash(strings.TrimPrefix(cleaned, "/")))
			if _, err := os.Stat(fullPath); os.IsNotExist(err) {
				if _, idxErr := os.Stat(indexPath); idxErr == nil {
					applyStaticCacheHeaders(w.Header(), &url.URL{Path: "/index.html"})
					http.ServeFile(w, r, indexPath)
					return
				}
			}
		}
		applyStaticCacheHeaders(w.Header(), r.URL)
		fs.ServeHTTP(w, r)
	})
}

func applyStaticCacheHeaders(h http.Header, u *url.URL) {
	urlPath := "/"
	hasVersionParam := false
	if u != nil {
		urlPath = u.Path
		hasVersionParam = strings.TrimSpace(u.Query().Get("v")) != ""
	}
	cleaned := path.Clean("/" + strings.TrimPrefix(urlPath, "/"))
	lower := strings.ToLower(cleaned)

	if cleaned == "/" || strings.HasSuffix(urlPath, "/") || strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") || lower == "/version.json" {
		h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		h.Set("Pragma", "no-cache")
		return
	}

	if strings.HasPrefix(lower, "/assets/") && !strings.HasPrefix(lower, "/assets/skins/") && !strings.HasPrefix(lower, "/assets/sounds/") {
		switch path.Ext(lower) {
		case ".js", ".mjs", ".css", ".woff2":
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
			return
		}
	}

	if hasVersionParam && (strings.HasPrefix(lower, "/assets/skins/") || strings.HasPrefix(lower, "/assets/sounds/") || lower == "/assets/ai-avatar.png") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}

	h.Set("Cache-Control", "no-cache")
}
