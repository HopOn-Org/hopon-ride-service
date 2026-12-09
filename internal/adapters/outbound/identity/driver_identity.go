package identity

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type DriverIdentityClient struct {
	BaseURL string
	HTTP    *http.Client
}

func NewDriverIdentityClient(base string) *DriverIdentityClient {
	return &DriverIdentityClient{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var _ ports.DriverIdentityResolver = (*DriverIdentityClient)(nil)

func (c *DriverIdentityClient) ResolveDriver(ctx context.Context, token string) (string, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) || token == "" || strings.ContainsAny(token, "\r\n") {
		return "", domain.ErrIdentityUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/drivers/me", nil)
	if err != nil {
		return "", domain.ErrIdentityUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", domain.ErrIdentityUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return "", domain.ErrForbidden
	}
	if resp.StatusCode != 200 {
		return "", domain.ErrIdentityUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 262145))
	if err != nil || len(body) > 262144 {
		return "", domain.ErrIdentityUnavailable
	}
	var profile struct {
		Driver struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
		} `json:"driver"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if json.Unmarshal(body, &profile) != nil || profile.Driver.UserID != profile.User.ID {
		return "", domain.ErrIdentityUnavailable
	}
	driver, err := uuid.Parse(profile.Driver.ID)
	if err != nil || driver == uuid.Nil {
		return "", domain.ErrIdentityUnavailable
	}
	user, err := uuid.Parse(profile.User.ID)
	if err != nil || user == uuid.Nil {
		return "", domain.ErrIdentityUnavailable
	}
	return driver.String(), nil
}
