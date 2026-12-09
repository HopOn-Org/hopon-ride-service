package config

import (
	"testing"
	"time"
)

func TestWorkerConfiguration(t *testing.T) {
	for key, value := range map[string]string{"DB_HOST": "localhost", "DB_NAME": "test", "DB_USER": "test", "DB_PASSWORD": "test", "MATCHING_SERVICE_URL": "https://matching.example", "RIDE_SERVICE_CLIENT_SECRET": "test", "GOOGLE_MAPS_API_KEY": "", "DISPATCH_POLL_INTERVAL": "3s", "MATCHING_SEARCH_TIMEOUT": "75s", "DISPATCH_BATCH_SIZE": "2"} {
		t.Setenv(key, value)
	}
	cfg, w, err := LoadWorker()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL == "" || cfg.RideServiceClientID == "" || w.PollInterval != 3*time.Second || w.SearchTimeout != 75*time.Second || w.BatchSize != 2 {
		t.Fatal("worker config not loaded")
	}
	for key, value := range map[string]string{"DISPATCH_POLL_INTERVAL": "bad", "DISPATCH_BATCH_SIZE": "0", "DISPATCH_MAX_ATTEMPTS": "bad", "DISPATCH_LEASE_DURATION": "1s"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, _, err := LoadWorker(); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}
