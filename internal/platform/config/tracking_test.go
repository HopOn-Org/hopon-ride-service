package config

import (
	"testing"
	"time"
)

func TestTrackingConfiguration(t *testing.T) {
	c, err := loadTracking()
	if err != nil || c.GPSMaxAge != 30*time.Second || c.ETAInterval != 20*time.Second || c.SyncInterval != 5*time.Second {
		t.Fatal(c, err)
	}
	for key, value := range map[string]string{"TRACKING_GPS_MAX_AGE": "0s", "TRACKING_ETA_INTERVAL": "1s", "TRACKING_ROUTES_TIMEOUT": "20s", "TRACKING_SYNC_INTERVAL": "60s"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := loadTracking(); err == nil {
				t.Fatal("unsafe timing accepted")
			}
		})
	}
}
