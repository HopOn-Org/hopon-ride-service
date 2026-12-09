package googlemaps

import (
	"bytes"
	"context"
	"encoding/json"
	"hopon-ride-service/internal/domain"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

type TrackingETAClient struct {
	APIKey string
	HTTP   *http.Client
}

func NewTrackingETAClient(key string, timeout time.Duration) *TrackingETAClient {
	return &TrackingETAClient{APIKey: key, HTTP: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *TrackingETAClient) CalculateETA(ctx context.Context, origin, dest domain.GeoPoint) (domain.TrackingETA, error) {
	if c.APIKey == "" {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	if origin.Validate() != nil || dest.Validate() != nil {
		return domain.TrackingETA{}, domain.ErrInvalidInput
	}
	body, err := json.Marshal(map[string]any{"origin": newWaypoint(origin), "destination": newWaypoint(dest), "travelMode": "DRIVE", "routingPreference": "TRAFFIC_AWARE", "languageCode": "en", "units": "METRIC"})
	if err != nil {
		return domain.TrackingETA{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, routesURL, bytes.NewReader(body))
	if err != nil {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", c.APIKey)
	req.Header.Set("X-Goog-FieldMask", "routes.distanceMeters,routes.duration,routes.polyline.encodedPolyline")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1048577))
	if err != nil || len(data) > 1048576 {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	var result struct {
		Routes []struct {
			Distance int64  `json:"distanceMeters"`
			Duration string `json:"duration"`
			Polyline struct {
				Encoded string `json:"encodedPolyline"`
			} `json:"polyline"`
		} `json:"routes"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Routes) == 0 {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	r := result.Routes[0]
	duration, err := time.ParseDuration(r.Duration)
	if err != nil || !strings.HasSuffix(r.Duration, "s") || duration < 0 || duration > 7*24*time.Hour || r.Distance < 0 || r.Distance > 10000000 || len(r.Polyline.Encoded) > 200000 {
		return domain.TrackingETA{}, domain.ErrRouteUnavailable
	}
	return domain.TrackingETA{DurationSeconds: int64(math.Ceil(duration.Seconds())), DistanceMeters: r.Distance, EncodedPolyline: r.Polyline.Encoded, CalculatedAt: time.Now().UTC()}, nil
}
