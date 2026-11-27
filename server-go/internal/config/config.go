package config

import "os"

// Config 汇总各 Go 微服务基础运行配置（后续可扩展 YAML / Viper / Etcd）。
type Config struct {
	GatewayAddr   string
	MatchAddr     string
	LobbyAddr     string
	ShopAddr      string
	BattleGRPC    string
	AIGRPC        string
	MySQLDSN      string
	RedisAddr     string
	MetricsAddr   string
	JWTSecret     string
	BotFallbackMs int
}

func LoadFromEnv() Config {
	return Config{
		GatewayAddr:   getEnv("GATEWAY_ADDR", ":8080"),
		MatchAddr:     getEnv("MATCH_ADDR", ":8081"),
		LobbyAddr:     getEnv("LOBBY_ADDR", ":8082"),
		ShopAddr:      getEnv("SHOP_ADDR", ":8083"),
		BattleGRPC:    getEnv("BATTLE_GRPC_ADDR", "127.0.0.1:50051"),
		AIGRPC:        getEnv("AI_GRPC_ADDR", "127.0.0.1:50052"),
		MySQLDSN:      getEnv("MYSQL_DSN", "xiangqi:xiangqi_dev@tcp(127.0.0.1:3306)/xiangqi_arena?parseTime=true"),
		RedisAddr:     getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		MetricsAddr:   getEnv("METRICS_ADDR", ":9100"),
		JWTSecret:     getEnv("JWT_SECRET", "dev-change-me-in-prod"),
		BotFallbackMs: 8000,
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
