package config

import (
	"fmt"
	"github.com/joho/godotenv"
	"hopon-ride-service/internal/application/usecase"
	"os"
	"strconv"
	"time"
)

// LoadWorker shares database/auth settings without requiring API-only Google keys.
func LoadWorker() (Config, usecase.DispatchWorkerConfig, error) {
	cfg := Config{}
	worker := usecase.DefaultDispatchWorkerConfig()
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return cfg, worker, fmt.Errorf("load .env: %w", err)
	}
	var err error
	cfg.DatabaseURL, err = loadDatabaseURL()
	if err != nil {
		return cfg, worker, err
	}
	cfg.KeycloakIssuer = getEnv("KEYCLOAK_ISSUER", "https://hopon-auth.duckdns.org/realms/hopon")
	cfg.MatchingServiceURL = getEnv("MATCHING_SERVICE_URL", "")
	cfg.LogLevel = getEnv("LOG_LEVEL", "info")
	if cfg.MatchingServiceURL == "" {
		return cfg, worker, fmt.Errorf("MATCHING_SERVICE_URL is required")
	}
	if err := configureMatchingAuth(&cfg); err != nil {
		return cfg, worker, err
	}
	for _, item := range []struct {
		key    string
		target *time.Duration
	}{
		{"DISPATCH_POLL_INTERVAL", &worker.PollInterval}, {"DISPATCH_RECONCILE_INTERVAL", &worker.ReconcileInterval},
		{"DISPATCH_REQUEST_TIMEOUT", &worker.RequestTimeout}, {"DISPATCH_LEASE_DURATION", &worker.LeaseDuration},
		{"MATCHING_SEARCH_TIMEOUT", &worker.SearchTimeout}, {"DISPATCH_RETRY_BASE", &worker.RetryBase}, {"DISPATCH_RETRY_MAX", &worker.RetryMax},
	} {
		*item.target, err = parseDuration(item.key, *item.target)
		if err != nil {
			return cfg, worker, err
		}
	}
	for _, item := range []struct {
		key    string
		target *int
	}{{"DISPATCH_BATCH_SIZE", &worker.BatchSize}, {"DISPATCH_MAX_ATTEMPTS", &worker.MaxAttempts}} {
		if value := os.Getenv(item.key); value != "" {
			*item.target, err = strconv.Atoi(value)
			if err != nil {
				return cfg, worker, fmt.Errorf("invalid %s", item.key)
			}
		}
	}
	return cfg, worker, worker.Validate()
}
