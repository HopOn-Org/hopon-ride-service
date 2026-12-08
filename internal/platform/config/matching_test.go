package config

import (
	"strings"
	"testing"
)

func TestMatchingAuthDefaults(t *testing.T) {
	t.Setenv("KEYCLOAK_TOKEN_URL", "")
	t.Setenv("RIDE_SERVICE_CLIENT_ID", "")
	t.Setenv("RIDE_SERVICE_CLIENT_SECRET", "test-secret")
	cfg := Config{KeycloakIssuer: "https://auth.example/realms/hopon/", MatchingServiceURL: "https://matching.example"}
	if err := configureMatchingAuth(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.KeycloakTokenURL != "https://auth.example/realms/hopon/protocol/openid-connect/token" || cfg.RideServiceClientID != "hopon-ride-service" {
		t.Fatal("incorrect matching auth defaults")
	}
	t.Setenv("KEYCLOAK_TOKEN_URL", "https://custom.example/token")
	t.Setenv("RIDE_SERVICE_CLIENT_ID", "custom-client")
	if err := configureMatchingAuth(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.KeycloakTokenURL != "https://custom.example/token" || cfg.RideServiceClientID != "custom-client" {
		t.Fatal("overrides not respected")
	}
}

func TestMatchingRequiresOwnSecret(t *testing.T) {
	t.Setenv("RIDE_SERVICE_CLIENT_SECRET", "")
	t.Setenv("MATCHING_SERVICE_TOKEN", "old-static-token")
	t.Setenv("RIDE_SERVICE_CLIENT_ID", "hopon-ride-service")
	cfg := Config{MatchingServiceURL: "https://matching.example"}
	if err := configureMatchingAuth(&cfg); err == nil || !strings.Contains(err.Error(), "RIDE_SERVICE_CLIENT_SECRET") {
		t.Fatal("missing secret must fail")
	}
	cfg.MatchingServiceURL = ""
	if err := configureMatchingAuth(&cfg); err != nil {
		t.Fatal(err)
	}
}
