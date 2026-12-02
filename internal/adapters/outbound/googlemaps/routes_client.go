package googlemaps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hopon-ride-service/internal/domain"
)

const routesURL = "https://routes.googleapis.com/directions/v2:computeRoutes"

type Client struct {
	APIKey string
	HTTP   *http.Client
}

func NewClient(
	apiKey string,
	timeout time.Duration,
) *Client {
	return &Client{
		APIKey: apiKey,
		HTTP: &http.Client{
			Timeout: timeout,
		},
	}
}

type waypoint struct {
	Location struct {
		LatLng domain.GeoPoint `json:"latLng"`
	} `json:"location"`
}

func newWaypoint(p domain.GeoPoint) map[string]any {
	return map[string]any{
		"location": map[string]any{
			"latLng": map[string]any{
				"latitude":  p.Latitude,
				"longitude": p.Longitude,
			},
		},
	}
}

func (c *Client) ComputeRoute(
	ctx context.Context,
	pickup domain.GeoPoint,
	dropoff domain.GeoPoint,
) (domain.RouteInfo, error) {
	if c.APIKey == "" {
		return domain.RouteInfo{},
			fmt.Errorf("Google Maps API key not configured")
	}

	payload := map[string]any{
		"origin":            newWaypoint(pickup),
		"destination":       newWaypoint(dropoff),
		"travelMode":        "DRIVE",
		"routingPreference": "TRAFFIC_AWARE",
		"languageCode":      "en",
		"units":             "METRIC",
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return domain.RouteInfo{}, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		routesURL,
		bytes.NewReader(data),
	)
	if err != nil {
		return domain.RouteInfo{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", c.APIKey)
	req.Header.Set(
		"X-Goog-FieldMask",
		"routes.distanceMeters,routes.duration,"+
			"routes.polyline.encodedPolyline",
	)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return domain.RouteInfo{},
			fmt.Errorf("%w: %v",
				domain.ErrRouteUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(
			io.LimitReader(resp.Body, 1024),
		)
		return domain.RouteInfo{},
			fmt.Errorf(
				"%w: status=%d details=%s",
				domain.ErrRouteUnavailable,
				resp.StatusCode,
				string(body),
			)
	}

	var result struct {
		Routes []struct {
			DistanceMeters int64  `json:"distanceMeters"`
			Duration       string `json:"duration"`
			Polyline       struct {
				EncodedPolyline string `json:"encodedPolyline"`
			} `json:"polyline"`
		} `json:"routes"`
	}

	if err := json.NewDecoder(
		io.LimitReader(resp.Body, 1<<20),
	).Decode(&result); err != nil {
		return domain.RouteInfo{},
			fmt.Errorf("%w: %v",
				domain.ErrRouteUnavailable, err)
	}

	if len(result.Routes) == 0 {
		return domain.RouteInfo{},
			domain.ErrRouteUnavailable
	}

	route := result.Routes[0]

	secondsText := strings.TrimSuffix(
		route.Duration,
		"s",
	)

	secondsFloat, err := strconv.ParseFloat(
		secondsText,
		64,
	)
	if err != nil {
		return domain.RouteInfo{},
			domain.ErrRouteUnavailable
	}

	duration := int64(secondsFloat + 0.5)

	if route.DistanceMeters <= 0 || duration <= 0 {
		return domain.RouteInfo{},
			domain.ErrRouteUnavailable
	}

	return domain.RouteInfo{
		DistanceMeters:  route.DistanceMeters,
		DurationSeconds: duration,
		EncodedPolyline: route.Polyline.EncodedPolyline,
	}, nil
}
