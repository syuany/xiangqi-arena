package config

import (
	"os"
	"strconv"
	"strings"
)

// Config 汇总各 Go 微服务基础运行配置（后续可扩展 YAML / Viper / Etcd）。
type Config struct {
	GatewayAddr     string
	StaticDir       string // 可选：H5 静态资源目录（如 web-client/dist），非空时由 Gateway 同端口托管
	DataDir         string // 可选：用户档案与商城皮肤持久化目录（落盘 users.json 与 shop.json）
	DevAccounts     []string
	GiftCode        string // 改名入口隐藏礼品码（兑换 +1,000,000 积分）
	MatchAddr       string
	LobbyAddr       string
	ShopAddr        string
	BattleBackend   string // "bridge" (默认本地 C++ battle_bridge) 或 "grpc" (Linux 生产 gRPC)
	BattleBridgeBin string // battle_bridge 可执行文件路径，留空则自动探测
	BattleGRPC      string
	AIBackend       string // "pikafish" (默认 PikaJieQi 揭棋引擎；二进制缺失时回退内置兜底策略)
	PikafishBin     string // PikaJieQi 可执行文件路径，留空则自动探测
	AIWorkers       int    // PikaJieQi 并发 Worker 进程池大小（<=0 默认等于 runtime.NumCPU()）
	AIQueueSize     int    // AI 优先级任务队列容量上限（<=0 默认 AIWorkers*8）
	ReplayDir       string // 可选：后台结构化对局记录落盘目录（每局 <match_id>.json）
	MySQLDSN        string
	RedisAddr       string
	MetricsAddr     string
	JWTSecret       string
	BotFallbackMs   int
}

// LoadFromEnv 从环境变量加载服务运行配置，缺省时使用本地开发默认值。
func LoadFromEnv() Config {
	rawDevAccounts, hasDevEnv := os.LookupEnv("DEV_ACCOUNTS")
	if !hasDevEnv {
		rawDevAccounts = "dev"
	}
	return Config{
		GatewayAddr:     getEnv("GATEWAY_ADDR", ":8080"),
		StaticDir:       getEnv("STATIC_DIR", ""),
		DataDir:         getEnv("DATA_DIR", ""),
		DevAccounts:     parseCSVList(rawDevAccounts),
		GiftCode:        getEnv("GIFT_CODE", "XIANGQI2026MILLION"),
		MatchAddr:       getEnv("MATCH_ADDR", ":8081"),
		LobbyAddr:       getEnv("LOBBY_ADDR", ":8082"),
		ShopAddr:        getEnv("SHOP_ADDR", ":8083"),
		BattleBackend:   getEnv("BATTLE_BACKEND", "bridge"),
		BattleBridgeBin: getEnv("BATTLE_BRIDGE_BIN", ""),
		BattleGRPC:      getEnv("BATTLE_GRPC_ADDR", "127.0.0.1:50051"),
		AIBackend:       getEnv("AI_BACKEND", "pikafish"),
		PikafishBin:     getEnv("PIKAFISH_BIN", ""),
		AIWorkers:       getEnvInt("AI_WORKERS", 0),
		AIQueueSize:     getEnvInt("AI_QUEUE_SIZE", 0),
		ReplayDir:       getEnv("REPLAY_DIR", ""),
		MySQLDSN:        getEnv("MYSQL_DSN", "xiangqi:xiangqi_dev@tcp(127.0.0.1:3306)/xiangqi_arena?parseTime=true&charset=utf8mb4"),
		RedisAddr:       getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		MetricsAddr:     getEnv("METRICS_ADDR", ""),
		JWTSecret:       getEnv("JWT_SECRET", "dev-change-me-in-prod"),
		BotFallbackMs:   8000,
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func parseCSVList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.ToLower(strings.TrimSpace(part))
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
