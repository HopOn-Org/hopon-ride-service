package handlers

import (
	"context"
	"github.com/gorilla/websocket"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type RideTrackingHandler struct {
	Tracking                                 *usecase.RideTrackingService
	Events                                   ports.RideEventSubscriber
	AllowedOrigins                           map[string]bool
	ETAInterval, RoutesTimeout, SyncInterval time.Duration
}
type trackingETAResult struct {
	target     domain.TrackingTarget
	gps        domain.DriverGPS
	eta        domain.TrackingETA
	err        error
	generation int
}

func (h *RideTrackingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetClaims(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", 401)
		return
	}
	if h.Tracking == nil || h.Events == nil || h.Tracking.Locations == nil || h.Tracking.ETA == nil {
		http.Error(w, "Tracking unavailable", 503)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	loadRide := func() (domain.Ride, error) {
		load, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		return h.Tracking.AuthorizedRide(load, r.PathValue("rideId"), claims.UserID)
	}
	ride, err := loadRide()
	if err != nil {
		writeError(w, err)
		return
	}
	if _, active := domain.TrackingTargetFor(ride.Status); !active {
		writeError(w, domain.ErrConflict)
		return
	}
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "WebSocket upgrade required", 426)
		return
	}
	originAllowed := func(r *http.Request) bool {
		o := r.Header.Get("Origin")
		if o == "" {
			return true
		}
		if len(h.AllowedOrigins) > 0 {
			return h.AllowedOrigins[o]
		}
		u, e := url.Parse(o)
		return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && strings.EqualFold(u.Host, r.Host)
	}
	if !originAllowed(r) {
		http.Error(w, "Origin rejected", 403)
		return
	}
	driver := *ride.DriverID
	locations, err := h.Tracking.Locations.Subscribe(ctx, driver)
	if err != nil {
		http.Error(w, "Driver stream unavailable", 503)
		return
	}
	defer locations.Close()
	statuses, err := h.Events.SubscribeRideEvents(ctx, ride.ID)
	if err != nil {
		http.Error(w, "Ride stream unavailable", 503)
		return
	}
	defer statuses.Close()
	ride, err = loadRide()
	if err != nil {
		writeError(w, err)
		return
	}
	if ride.DriverID == nil || *ride.DriverID != driver {
		writeError(w, domain.ErrConflict)
		return
	}
	if !time.Now().Before(claims.ExpiresAt) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	conn, err := (&websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: originAllowed}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	interval := h.ETAInterval
	if interval <= 0 {
		interval = 20 * time.Second
	}
	timeout := h.RoutesTimeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	syncInterval := h.SyncInterval
	if syncInterval <= 0 {
		syncInterval = 5 * time.Second
	}
	var gps *domain.DriverGPS
	var eta *domain.TrackingETA
	var lastGPS time.Time
	var lastAttempt time.Time
	var etaCancel context.CancelFunc
	results := make(chan trackingETAResult, 1)
	generation := 0
	running := false
	clearETA := func() {
		generation++
		if etaCancel != nil {
			etaCancel()
		}
		running = false
		eta = nil
		lastAttempt = time.Time{}
	}
	defer func() {
		if etaCancel != nil {
			etaCancel()
		}
	}()
	acceptGPS := func(value domain.DriverGPS) {
		if value.DriverID != driver || !h.Tracking.IsFresh(value, time.Now()) || value.RecordedAt.Before(lastGPS) || (value.RecordedAt.Equal(lastGPS) && gps != nil) {
			return
		}
		lastGPS = value.RecordedAt
		gps = &value
	}
	refreshGPS := func() {
		read, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		value, err := h.Tracking.Locations.GetLatest(read, driver)
		if err != nil {
			gps = nil
			eta = nil
			return
		}
		if !value.RecordedAt.Before(lastGPS) {
			acceptGPS(value)
		}
	}
	refreshGPS()
	// Recheck PostgreSQL before each emission, including GPS and asynchronous ETA
	// results. A missed status notification cannot keep GPS access alive.
	send := func() (bool, error) {
		if !time.Now().Before(claims.ExpiresAt) {
			conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "token expired"), time.Now().Add(time.Second))
			return false, nil
		}
		latest, err := loadRide()
		if err != nil {
			return false, err
		}
		if latest.DriverID == nil || *latest.DriverID != driver {
			return false, domain.ErrConflict
		}
		if latest.Status != ride.Status {
			clearETA()
		}
		ride = latest
		now := time.Now().UTC()
		if !now.Before(claims.ExpiresAt) {
			conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "token expired"), time.Now().Add(time.Second))
			return false, nil
		}
		update := h.Tracking.MakeUpdate(ride, gps, eta, now)
		if !update.LocationStale && update.ETA != nil && now.Sub(update.ETA.CalculatedAt) > 2*interval {
			update.ETA = nil
		}
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteJSON(update); err != nil {
			return false, err
		}
		if !update.TrackingActive {
			conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, "ride ended"), time.Now().Add(time.Second))
			return false, nil
		}
		return true, nil
	}
	startETA := func() {
		now := time.Now()
		if running || (!lastAttempt.IsZero() && now.Sub(lastAttempt) < interval) || gps == nil {
			return
		}
		update := h.Tracking.MakeUpdate(ride, gps, nil, now)
		if update.Location == nil || !update.TrackingActive || ride.Status == domain.RideDriverArrived {
			return
		}
		dest, target, _ := h.Tracking.DestinationFor(ride)
		point := *gps
		lastAttempt = now
		running = true
		jobGeneration := generation
		job, stop := context.WithTimeout(ctx, timeout)
		etaCancel = stop
		go func() {
			defer stop()
			value, err := h.Tracking.ETA.CalculateETA(job, point.Point(), dest)
			result := trackingETAResult{target: target, gps: point, eta: value, err: err, generation: jobGeneration}
			select {
			case results <- result:
			case <-ctx.Done():
			}
		}()
	}
	if active, err := send(); err != nil || !active {
		return
	}
	startETA()
	tick := time.NewTicker(syncInterval)
	defer tick.Stop()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	expiry := time.NewTimer(time.Until(claims.ExpiresAt))
	defer expiry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case <-expiry.C:
			conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "token expired"), time.Now().Add(time.Second))
			return
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case value, open := <-locations.Messages():
			if !open {
				return
			}
			acceptGPS(value)
			if active, err := send(); err != nil || !active {
				return
			}
			startETA()
		case event, open := <-statuses.Events():
			if !open {
				return
			}
			if event.RideID != ride.ID {
				continue
			}
			if active, err := send(); err != nil || !active {
				return
			}
			startETA()
		case result := <-results:
			if result.generation != generation {
				continue
			}
			running = false
			target, _ := domain.TrackingTargetFor(ride.Status)
			if result.err == nil && result.target == target && h.Tracking.IsFresh(result.gps, time.Now()) {
				eta = &result.eta
			} else {
				eta = nil
			}
			if active, err := send(); err != nil || !active {
				return
			}
			startETA()
		case <-tick.C:
			refreshGPS()
			if active, err := send(); err != nil || !active {
				return
			}
			startETA()
		}
	}
}
