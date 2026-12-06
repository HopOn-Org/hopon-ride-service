package handlers

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/domain"
)

// Live sends authoritative snapshots, including one immediately on reconnect.
// Database reads allow callbacks and WebSockets to use different API instances.
func (h *RideHandler) Live(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetClaims(r.Context())
	ride, err := h.Service.GetRide(r.Context(), r.PathValue("rideId"), claims.UserID, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ride.BelongsToPassenger(claims.UserID) {
		writeError(w, domain.ErrNotFound)
		return
	}
	// Default origin checks reject cross-origin browsers; native clients send
	// their bearer token in the Authorization header, never in the URL.
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	send := func(eventType string, ride domain.Ride) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(struct {
			Type string           `json:"type"`
			Ride dto.RideResponse `json:"ride"`
		}{eventType, dto.ToRideResponse(ride)})
	}
	if err := send("RIDE_SNAPSHOT", ride); err != nil {
		return
	}
	if ride.Status.IsTerminal() {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "ride ended"), time.Now().Add(time.Second))
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	expiry := time.NewTimer(time.Until(claims.ExpiresAt))
	defer expiry.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-expiry.C:
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "token expired"), time.Now().Add(time.Second))
			return
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case <-ticker.C:
			latest, err := h.Service.GetRide(r.Context(), ride.ID, claims.UserID, false)
			if err != nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "ride unavailable"), time.Now().Add(time.Second))
				return
			}
			if latest.Version == ride.Version {
				continue
			}
			ride = latest
			if err := send(string(ride.Status), ride); err != nil {
				return
			}
			if ride.Status.IsTerminal() {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "ride ended"), time.Now().Add(time.Second))
				return
			}
		}
	}
}
