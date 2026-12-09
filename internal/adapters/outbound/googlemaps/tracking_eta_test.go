package googlemaps

import (
	"context"
	"encoding/json"
	"hopon-ride-service/internal/domain"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type trackingTransport func(*http.Request) (*http.Response, error)

func (f trackingTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestTrackingETARoutesContract(t *testing.T) {
	c := NewTrackingETAClient("test-key", time.Second)
	for _, body := range []string{`{"routes":[{"distanceMeters":1234,"duration":"121.2s","polyline":{"encodedPolyline":"abc"}}]}`, `{"routes":[]}`, `{"routes":[{"duration":"NaNs"}]}`, `{"routes":[{"duration":"1h"}]}`} {
		c.HTTP.Transport = trackingTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != routesURL || r.Header.Get("X-Goog-Api-Key") != "test-key" || !strings.Contains(r.Header.Get("X-Goog-FieldMask"), "encodedPolyline") {
				t.Error("incorrect Routes request")
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["routingPreference"] != "TRAFFIC_AWARE" || payload["travelMode"] != "DRIVE" {
				t.Error("missing routing policy")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})
		eta, err := c.CalculateETA(context.Background(), domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, domain.GeoPoint{Latitude: 6.8, Longitude: 79.9})
		if strings.Contains(body, "121.2") {
			if err != nil || eta.DurationSeconds != 122 || eta.DistanceMeters != 1234 {
				t.Fatal(eta, err)
			}
		} else if err == nil {
			t.Fatal("invalid Routes response accepted")
		}
	}
}
