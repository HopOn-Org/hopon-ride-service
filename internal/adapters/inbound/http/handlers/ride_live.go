package handlers

import (
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/domain"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Live preserves the passenger app's existing URL and event names.
func (h *RideHandler) Live(w http.ResponseWriter, r *http.Request) { h.live(w, r, false) }

// WebSocket exposes the versioned ride.snapshot/ride.status envelope.
func (h *RideHandler) WebSocket(w http.ResponseWriter, r *http.Request) { h.live(w, r, true) }
func (h *RideHandler) live(w http.ResponseWriter, r *http.Request, modern bool) {
	claims, ok := middleware.GetClaims(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", 401)
		return
	}
	rideID, err := uuid.Parse(r.PathValue("rideId"))
	if err != nil || rideID == uuid.Nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	ride, err := h.Service.GetRide(r.Context(), rideID.String(), claims.UserID, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ride.BelongsToPassenger(claims.UserID) {
		writeError(w, domain.ErrNotFound)
		return
	}
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "WebSocket upgrade required", 426)
		return
	}
	if h.RideEvents == nil {
		http.Error(w, "Ride events unavailable", 503)
		return
	}
	checkOrigin := func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		if len(h.AllowedOrigins) > 0 {
			return h.AllowedOrigins[origin]
		}
		parsed, err := url.Parse(origin)
		return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.User == nil && parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == "" && strings.EqualFold(parsed.Host, r.Host)
	}
	if !checkOrigin(r) {
		http.Error(w, "WebSocket origin rejected", 403)
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: checkOrigin}
	// Confirm subscription before the snapshot to close the startup gap.
	subscription, err := h.RideEvents.SubscribeRideEvents(r.Context(), ride.ID)
	if err != nil {
		http.Error(w, "Ride events unavailable", 503)
		return
	}
	defer subscription.Close()
	ride, err = h.Service.GetRide(r.Context(), ride.ID, claims.UserID, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if !time.Now().Before(claims.ExpiresAt) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	send := func(initial bool) error {
		eventType := string(ride.Status)
		if initial {
			eventType = "RIDE_SNAPSHOT"
		}
		if modern {
			eventType = "ride.status"
			if initial {
				eventType = "ride.snapshot"
			}
		}
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(struct {
			Type    string            `json:"type"`
			RideID  string            `json:"ride_id"`
			Version int               `json:"version"`
			Status  domain.RideStatus `json:"status"`
			Ride    dto.RideResponse  `json:"ride"`
		}{eventType, ride.ID, ride.Version, ride.Status, dto.ToRideResponse(ride)})
	}
	closeTerminal := func() {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "ride ended"), time.Now().Add(time.Second))
	}
	if err := send(true); err != nil {
		return
	}
	if ride.Status.IsTerminal() {
		closeTerminal()
		return
	}
	refresh := func() error {
		latest, err := h.Service.GetRide(r.Context(), ride.ID, claims.UserID, false)
		if err != nil {
			return err
		}
		if latest.Version <= ride.Version {
			return nil
		}
		ride = latest
		return send(false)
	}
	syncInterval := h.LiveSyncInterval
	if syncInterval <= 0 {
		syncInterval = 60 * time.Second
	}
	syncTicker := time.NewTicker(syncInterval)
	defer syncTicker.Stop()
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
		case event, open := <-subscription.Events():
			if !open {
				return
			}
			if event.RideID != ride.ID || (event.Type != "ride.resync" && (event.Type != "ride.status.changed" || event.Version <= ride.Version)) {
				continue
			}
			if err := refresh(); err != nil {
				return
			}
			if ride.Status.IsTerminal() {
				closeTerminal()
				return
			}
		case <-syncTicker.C:
			if err := refresh(); err != nil {
				return
			}
			if ride.Status.IsTerminal() {
				closeTerminal()
				return
			}
		}
	}
}
