package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Tracking    TrackingConfig
	RideEvents  RideEventsConfig
	Environment string
	Port        string

	DatabaseURL string

	KeycloakIssuer   string
	KeycloakAudience string
	KeycloakJWKSURL  string

	GoogleMapsAPIKey    string
	GoogleRoutesTimeout time.Duration

	QuoteTTL              time.Duration
	MatchingSearchTimeout time.Duration
	Currency              string

	MatchingServiceURL      string
	IdentityServiceURL      string
	MatchingServiceToken    string
	KeycloakTokenURL        string
	RideServiceClientID     string
	RideServiceClientSecret string

	LogLevel string
}

func getEnv(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func parseDuration(
	key string,
	fallback time.Duration,
) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}

	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf(
			"invalid duration for %s", key,
		)
	}

	return duration, nil
}

func Load() (Config, error) {
	// Deployment environment variables take precedence over the local .env file.
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	databaseURL, err := loadDatabaseURL()
	if err != nil {
		return Config{}, err
	}

	routeTimeout, err := parseDuration(
		"GOOGLE_ROUTES_TIMEOUT",
		8*time.Second,
	)
	if err != nil {
		return Config{}, err
	}

	quoteTTL, err := parseDuration(
		"QUOTE_TTL",
		5*time.Minute,
	)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Environment: getEnv(
			"APP_ENV", "development",
		),
		Port: getEnv(
			"PORT", "8080",
		),
		DatabaseURL: databaseURL,

		KeycloakIssuer: getEnv(
			"KEYCLOAK_ISSUER",
			"https://hopon-auth.duckdns.org/realms/hopon",
		),
		KeycloakAudience: getEnv(
			"KEYCLOAK_AUDIENCE", "hopon-ride-api",
		),
		KeycloakJWKSURL: getEnv(
			"KEYCLOAK_JWKS_URL",
			"https://hopon-auth.duckdns.org/realms/hopon/protocol/openid-connect/certs",
		),

		GoogleMapsAPIKey:    os.Getenv("GOOGLE_MAPS_API_KEY"),
		GoogleRoutesTimeout: routeTimeout,

		QuoteTTL: quoteTTL,
		Currency: getEnv(
			"DEFAULT_CURRENCY", "LKR",
		),

		MatchingServiceURL: os.Getenv(
			"MATCHING_SERVICE_URL",
		),
		IdentityServiceURL: getEnv("IDENTITY_SERVICE_URL", "https://hopon-identity-service-183823945736.asia-south1.run.app"),
		MatchingServiceToken: os.Getenv(
			"MATCHING_SERVICE_TOKEN",
		),

		LogLevel: getEnv("LOG_LEVEL", "info"),
	}
	cfg.MatchingSearchTimeout, err = parseDuration("MATCHING_SEARCH_TIMEOUT", 90*time.Second)
	if err != nil {
		return Config{}, err
	}
	if err := configureMatchingAuth(&cfg); err != nil {
		return Config{}, err
	}

	if cfg.GoogleMapsAPIKey == "" {
		return Config{}, fmt.Errorf(
			"GOOGLE_MAPS_API_KEY is required",
		)
	}
	cfg.RideEvents, err = loadRideEvents()
	if err != nil {
		return Config{}, err
	}
	cfg.Tracking, err = loadTracking()
	if err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func configureMatchingAuth(cfg *Config) error {
	cfg.KeycloakTokenURL = getEnv("KEYCLOAK_TOKEN_URL", strings.TrimRight(cfg.KeycloakIssuer, "/")+"/protocol/openid-connect/token")
	cfg.RideServiceClientID = getEnv("RIDE_SERVICE_CLIENT_ID", "hopon-ride-service")
	cfg.RideServiceClientSecret = os.Getenv("RIDE_SERVICE_CLIENT_SECRET")
	if strings.TrimSpace(cfg.MatchingServiceURL) != "" && strings.TrimSpace(cfg.RideServiceClientSecret) == "" {
		return fmt.Errorf("RIDE_SERVICE_CLIENT_SECRET is required when MATCHING_SERVICE_URL is set; use the Keycloak %s client secret (MATCHING_SERVICE_TOKEN is no longer used)", cfg.RideServiceClientID)
	}
	return nil
}

func loadDatabaseURL() (string, error) {
	for _, key := range []string{"DB_HOST", "DB_NAME", "DB_USER", "DB_PASSWORD"} {
		if strings.TrimSpace(os.Getenv(key)) == "" {
			return "", fmt.Errorf("%s is required", key)
		}
	}

	port := getEnv("DB_PORT", "5432")
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", fmt.Errorf("DB_PORT must be between 1 and 65535")
	}

	connectionURL := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(getEnv("DB_USER", ""), os.Getenv("DB_PASSWORD")),
		Host:   net.JoinHostPort(getEnv("DB_HOST", ""), port),
		Path:   "/" + getEnv("DB_NAME", ""),
	}
	query := url.Values{}
	query.Set("sslmode", getEnv("DB_SSLMODE", "require"))
	connectionURL.RawQuery = query.Encode()
	return connectionURL.String(), nil
}
