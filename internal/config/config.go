package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	HTTPAddr     string
	Env          string
	DBPath       string
	BookCacheTTL time.Duration
}

func Load() (*Config, error) {
	ttl, err := time.ParseDuration(getenv("BOOK_CACHE_TTL", "2h"))
	if err != nil {
		return nil, fmt.Errorf("BOOK_CACHE_TTL: %w", err)
	}
	return &Config{
		HTTPAddr:     getenv("HTTP_ADDR", ":8080"),
		Env:          getenv("APP_ENV", "dev"),
		DBPath:       getenv("DB_PATH", "./bm_project.db"),
		BookCacheTTL: ttl,
	}, nil
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
