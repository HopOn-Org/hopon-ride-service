package matching

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var ErrMatchingHTTP = errors.New("ride assignment HTTP request failed")

type ServiceClient struct {
	BaseURL, TokenURL, ClientID, ClientSecret string
	HTTP                                      *http.Client
	mu                                        sync.Mutex
	accessToken                               string
	expiresAt                                 time.Time
}

var _ ports.MatchingClient = (*ServiceClient)(nil)

func NewServiceClient(base, token, id, secret string) *ServiceClient {
	return &ServiceClient{BaseURL: strings.TrimRight(base, "/"), TokenURL: token, ClientID: id, ClientSecret: secret, HTTP: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func safeServiceURL(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))
}

func decodeBody(body io.Reader, value any, max int64) error {
	b, err := io.ReadAll(io.LimitReader(body, max+1))
	if err != nil || int64(len(b)) > max {
		return ErrMatchingHTTP
	}
	if json.Unmarshal(b, value) != nil {
		return ErrMatchingHTTP
	}
	return nil
}

func (c *ServiceClient) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.accessToken != "" && time.Now().Before(c.expiresAt) {
		return c.accessToken, nil
	}
	values := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, "POST", c.TokenURL, strings.NewReader(values.Encode()))
	if err != nil {
		return "", ErrMatchingHTTP
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.ClientID, c.ClientSecret)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrMatchingHTTP
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("token endpoint HTTP %d: %w", resp.StatusCode, ErrMatchingHTTP)
	}
	var data struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		TokenType   string `json:"token_type"`
	}
	if decodeBody(resp.Body, &data, 16384) != nil || data.AccessToken == "" || strings.ContainsAny(data.AccessToken, "\r\n") || data.ExpiresIn < 1 || data.ExpiresIn > 86400 || !strings.EqualFold(data.TokenType, "Bearer") {
		return "", ErrMatchingHTTP
	}
	life := time.Duration(data.ExpiresIn) * time.Second
	safety := 30 * time.Second
	if life <= safety {
		safety = life / 2
	}
	c.accessToken = data.AccessToken
	c.expiresAt = time.Now().Add(life - safety)
	return c.accessToken, nil
}

var _ ports.MatchCancellationClient = (*ServiceClient)(nil)

func (c *ServiceClient) send(ctx context.Context, id, path string, body any) error {
	parsed, e := uuid.Parse(id)
	if c == nil || c.HTTP == nil || !safeServiceURL(c.BaseURL) || !safeServiceURL(c.TokenURL) || c.ClientID == "" || c.ClientSecret == "" || e != nil || parsed == uuid.Nil {
		return ErrMatchingHTTP
	}
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.token(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", id)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return ErrMatchingHTTP
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode == 401 && attempt == 0 {
			c.mu.Lock()
			if c.accessToken == token {
				c.accessToken = ""
			}
			c.mu.Unlock()
			continue
		}
		if resp.StatusCode != 200 && resp.StatusCode != 202 && resp.StatusCode != 204 {
			return fmt.Errorf("matching HTTP %d: %w", resp.StatusCode, ErrMatchingHTTP)
		}
		return nil
	}
	return ErrMatchingHTTP
}
func (c *ServiceClient) RequestMatch(ctx context.Context, q ports.MatchRequest) error {
	return c.send(ctx, q.RideID, "/internal/v1/matches", q)
}
func (c *ServiceClient) CancelMatch(ctx context.Context, id string) error {
	return c.send(ctx, id, "/internal/v1/matches/"+url.PathEscape(id)+"/cancel", nil)
}
