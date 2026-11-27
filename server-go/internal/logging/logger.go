package logging

import (
	"os"
	"strings"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// New creates a structured zap.Logger tagged with the given service name.
// It honors LOG_ENV ("development" for console output, production JSON by
// default) and LOG_LEVEL ("debug", "info", "warn", "error").
func New(service string) *zap.Logger {
	var cfg zap.Config
	env := strings.ToLower(strings.TrimSpace(os.Getenv("LOG_ENV")))
	if env == "dev" || env == "development" {
		cfg = zap.NewDevelopmentConfig()
	} else {
		cfg = zap.NewProductionConfig()
		cfg.EncoderConfig.TimeKey = "ts"
		cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	}

	if rawLevel := strings.TrimSpace(os.Getenv("LOG_LEVEL")); rawLevel != "" {
		if lvl, err := zapcore.ParseLevel(rawLevel); err == nil {
			cfg.Level = zap.NewAtomicLevelAt(lvl)
		}
	}

	logger, err := cfg.Build()
	if err != nil {
		return zap.NewNop()
	}
	if service != "" {
		logger = logger.With(zap.String("service", service))
	}
	return logger
}
