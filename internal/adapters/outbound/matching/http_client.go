package matching

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
)

type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (c *Client) RequestMatch(
	ctx context.Context,
	request ports.MatchRequest,
) error {
	if c.BaseURL == "" {
		return nil
	}

	body, err := json.Marshal(request)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.BaseURL+"/internal/v1/matches",
		bytes.NewReader(body),
	)
	if err != nil {
		return err
	}

	req.Header.Set(
		"Content-Type",
		"application/json",
	)
	req.Header.Set(
		"Idempotency-Key",
		request.RideID,
	)

	if c.Token != "" {
		req.Header.Set(
			"Authorization",
			"Bearer "+c.Token,
		)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf(
			"%w: %v",
			domain.ErrMatchingFailed,
			err,
		)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(
		io.Discard,
		io.LimitReader(resp.Body, 4096),
	)

	if resp.StatusCode != http.StatusOK &&
		resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf(
			"%w: HTTP %d",
			domain.ErrMatchingFailed,
			resp.StatusCode,
		)
	}

	return nil
}
