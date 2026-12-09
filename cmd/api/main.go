package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	httpadapter "hopon-ride-service/internal/adapters/inbound/http"
	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"

	"hopon-ride-service/internal/adapters/outbound/googlemaps"
	"hopon-ride-service/internal/adapters/outbound/identity"
	"hopon-ride-service/internal/adapters/outbound/matching"
	"hopon-ride-service/internal/adapters/outbound/messaging"
	"hopon-ride-service/internal/adapters/outbound/postgres"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"

	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"

	"hopon-ride-service/internal/platform/config"
	"hopon-ride-service/internal/platform/database"
	"hopon-ride-service/internal/platform/logger"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	appLogger := logger.New(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	db, err := database.Connect(
		ctx,
		cfg.DatabaseURL,
	)
	if err != nil {
		appLogger.Error(
			"Database connection failed",
			"error", err,
		)
		os.Exit(1)
	}
	defer db.Close()
	redisClient, err := redisadapter.NewClient(ctx, cfg.RideEvents.RedisURL)
	if err != nil {
		appLogger.Error("Redis initialization failed")
		os.Exit(1)
	}
	defer redisClient.Close()
	rideEventBus := redisadapter.NewRideEventBus(redisClient)

	auth, err := middleware.NewAuth(
		cfg.KeycloakJWKSURL,
		cfg.KeycloakIssuer,
		cfg.KeycloakAudience,
	)
	if err != nil {
		appLogger.Error(
			"Keycloak JWKS setup failed",
			"error", err,
		)
		os.Exit(1)
	}

	rideRepo := postgres.NewRideRepository(db)
	rideRepo.SearchTimeout = cfg.MatchingSearchTimeout
	quoteRepo := postgres.NewQuoteRepository(db)
	pricingRepo := postgres.NewPricingRepository(db)

	routesClient := googlemaps.NewClient(
		cfg.GoogleMapsAPIKey,
		cfg.GoogleRoutesTimeout,
	)

	var matchingClient ports.MatchingClient

	if cfg.MatchingServiceURL != "" {
		matchingClient = matching.NewServiceClient(cfg.MatchingServiceURL, cfg.KeycloakTokenURL, cfg.RideServiceClientID, cfg.RideServiceClientSecret)
	}

	eventPublisher := messaging.NewLogPublisher(
		appLogger,
	)

	service := usecase.NewService(
		rideRepo,
		quoteRepo,
		pricingRepo,
		routesClient,
		matchingClient,
		eventPublisher,
		cfg.QuoteTTL,
		cfg.Currency,
	)

	router := httpadapter.NewRouter(
		httpadapter.Handlers{
			RideTracking: &handlers.RideTrackingHandler{
				Tracking: usecase.NewRideTrackingService(rideRepo, redisadapter.NewDriverTrackingSource(redisClient), googlemaps.NewTrackingETAClient(cfg.GoogleMapsAPIKey, cfg.Tracking.RoutesTimeout), cfg.Tracking.GPSMaxAge),
				Events:   rideEventBus, AllowedOrigins: cfg.RideEvents.AllowedOrigins, ETAInterval: cfg.Tracking.ETAInterval, RoutesTimeout: cfg.Tracking.RoutesTimeout, SyncInterval: cfg.Tracking.SyncInterval,
			},
			Quotes: &handlers.QuoteHandler{
				Service: service,
			},
			Rides: &handlers.RideHandler{
				Service:          service,
				Logger:           appLogger,
				RideEvents:       rideEventBus,
				AllowedOrigins:   cfg.RideEvents.AllowedOrigins,
				LiveSyncInterval: cfg.RideEvents.SyncInterval,
			},
			Drivers: &handlers.DriverHandler{
				Service:  service,
				Identity: identity.NewDriverIdentityClient(cfg.IdentityServiceURL),
			},
			Admin: &handlers.AdminHandler{
				Service: service,
			},
			Internal: &handlers.InternalHandler{
				Service: service,
			},
		},
		auth,
	)

	handler := middleware.Recovery(appLogger)(
		middleware.Logging(appLogger)(router),
	)

	server := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		appLogger.Info(
			"Starting HopOn Ride Service",
			"port", cfg.Port,
			"environment", cfg.Environment,
		)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			appLogger.Error(
				"HTTP server failed",
				"error", err,
			)
			stop()
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		appLogger.Error(
			"Graceful shutdown failed",
			"error", err,
		)
	}

	appLogger.Info("HopOn Ride Service stopped")
}
