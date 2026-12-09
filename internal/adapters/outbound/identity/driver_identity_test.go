package identity

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/domain"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedDriverProfileMapping(t *testing.T) {
	driver, user := uuid.NewString(), uuid.NewString()
	for _, status := range []int{200, 401, 403, 500, 302} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/drivers/me" || r.Header.Get("Authorization") != "Bearer driver-token" {
					t.Error("invalid identity request")
				}
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(map[string]any{"driver": map[string]string{"id": driver, "user_id": user}, "user": map[string]string{"id": user}})
			}))
			defer server.Close()
			id, err := NewDriverIdentityClient(server.URL).ResolveDriver(context.Background(), "driver-token")
			if status == 200 {
				if err != nil || id != driver {
					t.Fatal(id, err)
				}
			} else if status == 401 || status == 403 {
				if !errors.Is(err, domain.ErrForbidden) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, domain.ErrIdentityUnavailable) {
				t.Fatal(err)
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"driver":{"id":"` + driver + `","user_id":"different"},"user":{"id":"` + user + `"}}`))
	}))
	defer server.Close()
	if _, err := NewDriverIdentityClient(server.URL).ResolveDriver(context.Background(), "driver-token"); !errors.Is(err, domain.ErrIdentityUnavailable) {
		t.Fatal("inconsistent identity accepted", err)
	}
}
