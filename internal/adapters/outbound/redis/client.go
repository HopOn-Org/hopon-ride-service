package redis

import (
	"context"
	"crypto/tls"
	"fmt"
	goredis "github.com/redis/go-redis/v9"
	"time"
)

func NewClient(ctx context.Context, rawURL string) (*goredis.Client, error) {
	if rawURL == "" {
		return nil, fmt.Errorf("REDIS_URL is required")
	}
	options, err := goredis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_URL")
	}
	if options.TLSConfig != nil {
		if options.TLSConfig.InsecureSkipVerify {
			return nil, fmt.Errorf("REDIS_URL must not disable TLS certificate verification")
		}
		options.TLSConfig.MinVersion = tls.VersionTLS12
	}
	options.DialTimeout = 5 * time.Second
	options.ReadTimeout = 5 * time.Second
	options.WriteTimeout = 5 * time.Second
	options.ContextTimeoutEnabled = true
	options.PoolSize = 20
	client := goredis.NewClient(options)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("Redis connection failed")
	}
	return client, nil
}
