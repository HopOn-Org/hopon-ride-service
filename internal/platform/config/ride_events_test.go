package config

import (
	"testing"
	"time"
)

func TestRideEventsConfig(t *testing.T) {
	t.Setenv("REDIS_URL", "redis://localhost:6379")
	t.Setenv("WS_ALLOWED_ORIGINS", "https://passenger.example, https://admin.example")
	t.Setenv("WS_SYNC_INTERVAL", "60s")
	cfg, err := loadRideEvents()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyncInterval != time.Minute || !cfg.AllowedOrigins["https://passenger.example"] || cfg.Worker.LeaseDuration != 180*time.Second {
		t.Fatal("incorrect config")
	}
	for key, value := range map[string]string{"REDIS_URL": "", "WS_ALLOWED_ORIGINS": "*", "WS_SYNC_INTERVAL": "1s", "RIDE_EVENTS_BATCH_SIZE": "bad", "RIDE_EVENTS_LEASE_DURATION": "1s", "RIDE_EVENTS_RETRY_MAX": "1s"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := loadRideEvents(); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
	for key, value := range map[string]string{"DB_HOST": "localhost", "DB_NAME": "test", "DB_USER": "test", "DB_PASSWORD": "test", "GOOGLE_MAPS_API_KEY": "", "MATCHING_SERVICE_URL": "", "RIDE_SERVICE_CLIENT_SECRET": ""} {
		t.Setenv(key, value)
	}
	if cfg, _, err := LoadRideEventsWorker(); err != nil || cfg.DatabaseURL == "" {
		t.Fatalf("notification worker needs only DB and Redis: %v", err)
	}
}
