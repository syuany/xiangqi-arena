package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"xiangqi-arena/internal/config"
	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/shop"
)

type infraDeps struct {
	userStore   *lobby.UserStore
	shopSvc     *shop.Service
	leaderboard lobby.LeaderboardStore
	chatSvc     *lobby.ChatService
	closers     []func() error
}

func (d *infraDeps) Close() {
	for _, fn := range d.closers {
		_ = fn()
	}
}

func wireInfra(cfg config.Config, logger *zap.Logger) *infraDeps {
	deps := &infraDeps{}
	requireInfra := strings.EqualFold(os.Getenv("REQUIRE_INFRA"), "1") ||
		strings.EqualFold(os.Getenv("REQUIRE_INFRA"), "true")

	// 1. 探测并连接 Redis（分布式锁、皮肤缓存、排行榜 ZSET、聊天 Pub/Sub）
	var rdb *redis.Client
	if cfg.RedisAddr != "" {
		candidate := redis.NewClient(&redis.Options{
			Addr:         cfg.RedisAddr,
			DialTimeout:  2 * time.Second,
			ReadTimeout:  2 * time.Second,
			WriteTimeout: 2 * time.Second,
		})
		pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := candidate.Ping(pingCtx).Err()
		cancel()
		if err == nil {
			rdb = candidate
			deps.closers = append(deps.closers, rdb.Close)
			logger.Info("connected to Redis",
				zap.String("redis_addr", cfg.RedisAddr),
			)
		} else {
			_ = candidate.Close()
			if requireInfra {
				logger.Fatal("Redis required (REQUIRE_INFRA=1) but ping failed",
					zap.String("redis_addr", cfg.RedisAddr),
					zap.Error(err),
				)
			}
			logger.Warn("Redis unavailable; falling back to in-memory locker/leaderboard/chat",
				zap.String("redis_addr", cfg.RedisAddr),
				zap.Error(err),
			)
		}
	}

	// 2. 探测并连接 MySQL（用户档案、对局结算、商城钱包、库存、幂等订单）
	var (
		mysqlDB  *sql.DB
		shopRepo shop.Repository
	)
	if cfg.MySQLDSN != "" {
		db, err := sql.Open("mysql", cfg.MySQLDSN)
		if err == nil {
			db.SetMaxOpenConns(50)
			db.SetMaxIdleConns(25)
			db.SetConnMaxLifetime(5 * time.Minute)
			pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err = db.PingContext(pingCtx)
			cancel()
			if err == nil {
				mysqlDB = db
				shopRepo = shop.NewMySQLRepository(db)
				deps.closers = append(deps.closers, db.Close)
				logger.Info("connected to MySQL (user store & shop repository)")
			} else {
				_ = db.Close()
			}
		}
		if shopRepo == nil {
			if requireInfra {
				logger.Fatal("MySQL required (REQUIRE_INFRA=1) but ping failed", zap.Error(err))
			}
			logger.Warn("MySQL unavailable; falling back to local file/memory user & shop repository",
				zap.Error(err),
			)
		}
	}

	// 3. 初始化 UserStore（优先 MySQL 单行持久化，无 MySQL 时回退 JSON/内存）与商城降级仓储
	var userOpts []lobby.UserStoreOption
	if mysqlDB != nil {
		userOpts = append(userOpts, lobby.WithMySQL(mysqlDB))
	}
	if cfg.DataDir != "" {
		if mkErr := os.MkdirAll(cfg.DataDir, 0o755); mkErr != nil {
			logger.Fatal("failed to create DATA_DIR",
				zap.String("data_dir", cfg.DataDir),
				zap.Error(mkErr),
			)
		}
		usersFile := filepath.Join(cfg.DataDir, "users.json")
		userOpts = append(userOpts, lobby.WithStateFile(usersFile))
		deps.userStore = lobby.NewUserStore(userOpts...)
		if loadErr := deps.userStore.LoadErr(); loadErr != nil {
			logger.Fatal("failed to load persisted user store",
				zap.String("users_file", usersFile),
				zap.Error(loadErr),
			)
		}
		if shopRepo == nil {
			shopFile := filepath.Join(cfg.DataDir, "shop.json")
			fileRepo, repoErr := shop.NewFileBackedRepository(shopFile)
			if repoErr != nil {
				logger.Fatal("failed to load persisted shop repository",
					zap.String("shop_file", shopFile),
					zap.Error(repoErr),
				)
			}
			shopRepo = fileRepo
		}
	} else {
		deps.userStore = lobby.NewUserStore(userOpts...)
		if loadErr := deps.userStore.LoadErr(); loadErr != nil {
			logger.Fatal("failed to initialize user store", zap.Error(loadErr))
		}
		if shopRepo == nil {
			shopRepo = shop.NewMemoryRepository()
		}
	}

	// 4. 组装 ShopService、Leaderboard、ChatService
	shopOpts := []shop.Option{shop.WithRepository(shopRepo)}
	if rdb != nil {
		shopOpts = append(shopOpts,
			shop.WithLocker(shop.NewRedisLocker(rdb)),
			shop.WithRedisCache(rdb),
		)
		deps.leaderboard = lobby.NewRedisLeaderboard(rdb, "xiangqi:leaderboard:jieqi")
		deps.chatSvc = lobby.NewChatService(lobby.WithChatBroker(lobby.NewRedisChatBroker(rdb)))
	} else {
		deps.leaderboard = lobby.NewMemoryLeaderboard()
		deps.chatSvc = lobby.NewChatService()
	}
	deps.shopSvc = shop.NewService(shopOpts...)

	return deps
}
