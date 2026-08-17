package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	HTTPAddr      string
	DataFile      string
	SLAInterval   time.Duration
	StockInterval time.Duration
}

func Load() Config {
	return Config{
		HTTPAddr:      EnvStr("ESS_HTTP_ADDR", ":53993"),
		DataFile:      EnvStr("ESS_DATA_FILE", "data/ess-ops.json"),
		SLAInterval:   EnvDur("ESS_SLA_INTERVAL", 5*time.Second),
		StockInterval: EnvDur("ESS_STOCK_INTERVAL", 10*time.Second),
	}
}

func EnvStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func EnvDur(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		if n, err := strconv.Atoi(v); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return def
}
