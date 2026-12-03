package e2e_test

import (
	"net/http"
	"os"
	"testing"
	"time"
)

func TestHealthEndpoint(t *testing.T) {
	baseURL := os.Getenv("RIDE_SERVICE_TEST_URL")
	if baseURL == "" {
		t.Skip("RIDE_SERVICE_TEST_URL not configured")
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	resp, err := client.Get(baseURL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf(
			"expected HTTP 200, got %d",
			resp.StatusCode,
		)
	}
}
