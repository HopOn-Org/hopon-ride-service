package main

import (
	"context"
	"hopon-ride-service/internal/adapters/outbound/matching"
	"hopon-ride-service/internal/adapters/outbound/postgres"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/platform/config"
	"hopon-ride-service/internal/platform/database"
	"hopon-ride-service/internal/platform/logger"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	log := logger.New(os.Getenv("LOG_LEVEL"))
	cfg, workerCfg, err := config.LoadWorker()
	if err != nil {
		log.Error("worker configuration failed", "error", err)
		os.Exit(1)
	}
	log = logger.New(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("worker database connection failed")
		os.Exit(1)
	}
	defer db.Close()
	client := matching.NewServiceClient(cfg.MatchingServiceURL, cfg.KeycloakTokenURL, cfg.RideServiceClientID, cfg.RideServiceClientSecret)
	client.HTTP.Timeout = workerCfg.RequestTimeout
	rides := postgres.NewRideRepository(db)
	rides.SearchTimeout = workerCfg.SearchTimeout
	worker := usecase.NewDispatchWorker(postgres.NewOutboxRepository(db), rides, client, log, workerCfg)
	if err := worker.Run(ctx); err != nil {
		log.Error("worker failed", "error", err)
		os.Exit(1)
	}
}
