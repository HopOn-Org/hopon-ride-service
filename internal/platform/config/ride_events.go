package config

import (
	"fmt"
	"github.com/joho/godotenv"
	"hopon-ride-service/internal/application/usecase"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type RideEventsConfig struct {
	RedisURL       string
	AllowedOrigins map[string]bool
	SyncInterval   time.Duration
	Worker         usecase.RideEventWorkerConfig
}

func loadRideEvents() (RideEventsConfig, error) {
	cfg := RideEventsConfig{RedisURL: getEnv("REDIS_URL", ""), AllowedOrigins: make(map[string]bool), Worker: usecase.DefaultRideEventWorkerConfig()}
	if cfg.RedisURL == "" {
		return cfg, fmt.Errorf("REDIS_URL is required")
	}
	for _, origin := range strings.Split(os.Getenv("WS_ALLOWED_ORIGINS"), ",") {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return cfg, fmt.Errorf("invalid WS_ALLOWED_ORIGINS")
		}
		cfg.AllowedOrigins[origin] = true
	}
	var err error
	cfg.SyncInterval, err = parseDuration("WS_SYNC_INTERVAL", 60*time.Second)
	if err != nil {
		return cfg, err
	}
	if cfg.SyncInterval < 10*time.Second {
		return cfg, fmt.Errorf("WS_SYNC_INTERVAL must be at least 10s")
	}
	for _, item := range []struct {
		key    string
		target *time.Duration
	}{
		{"RIDE_EVENTS_POLL_INTERVAL", &cfg.Worker.PollInterval}, {"RIDE_EVENTS_PUBLISH_TIMEOUT", &cfg.Worker.PublishTimeout}, {"RIDE_EVENTS_LEASE_DURATION", &cfg.Worker.LeaseDuration}, {"RIDE_EVENTS_RETRY_BASE", &cfg.Worker.RetryBase}, {"RIDE_EVENTS_RETRY_MAX", &cfg.Worker.RetryMax},
	} {
		*item.target, err = parseDuration(item.key, *item.target)
		if err != nil {
			return cfg, err
		}
	}
	if value := os.Getenv("RIDE_EVENTS_BATCH_SIZE"); value != "" {
		cfg.Worker.BatchSize, err = strconv.Atoi(value)
		if err != nil {
			return cfg, fmt.Errorf("invalid RIDE_EVENTS_BATCH_SIZE")
		}
	}
	return cfg, cfg.Worker.Validate()
}

// LoadRideEventsWorker needs only the existing DB settings and Redis.
func LoadRideEventsWorker() (Config, RideEventsConfig, error) {
	cfg := Config{}
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return cfg, RideEventsConfig{}, fmt.Errorf("load .env: %w", err)
	}
	var err error
	cfg.DatabaseURL, err = loadDatabaseURL()
	if err != nil {
		return cfg, RideEventsConfig{}, err
	}
	cfg.LogLevel = getEnv("LOG_LEVEL", "info")
	events, err := loadRideEvents()
	return cfg, events, err
}
