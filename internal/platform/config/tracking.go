package config

import (
	"fmt"
	"time"
)

type TrackingConfig struct{ GPSMaxAge, ETAInterval, RoutesTimeout, SyncInterval time.Duration }

func loadTracking() (TrackingConfig, error) {
	c := TrackingConfig{GPSMaxAge: 30 * time.Second, ETAInterval: 20 * time.Second, RoutesTimeout: 8 * time.Second, SyncInterval: 5 * time.Second}
	for _, item := range []struct {
		key    string
		target *time.Duration
	}{{"TRACKING_GPS_MAX_AGE", &c.GPSMaxAge}, {"TRACKING_ETA_INTERVAL", &c.ETAInterval}, {"TRACKING_ROUTES_TIMEOUT", &c.RoutesTimeout}, {"TRACKING_SYNC_INTERVAL", &c.SyncInterval}} {
		value, err := parseDuration(item.key, *item.target)
		if err != nil {
			return c, err
		}
		*item.target = value
	}
	if c.GPSMaxAge < 5*time.Second || c.GPSMaxAge > 2*time.Minute || c.ETAInterval < 5*time.Second || c.RoutesTimeout > 15*time.Second || c.SyncInterval < time.Second || c.SyncInterval > 10*time.Second {
		return c, fmt.Errorf("invalid tracking timing configuration")
	}
	return c, nil
}
