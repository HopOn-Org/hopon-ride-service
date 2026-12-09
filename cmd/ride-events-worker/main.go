package main

import (
	"context"
	"hopon-ride-service/internal/adapters/outbound/postgres"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"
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
	cfg, eventCfg, err := config.LoadRideEventsWorker()
	if err != nil {
		log.Error("ride events configuration failed", "error", err)
		os.Exit(1)
	}
	log = logger.New(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("ride events database connection failed")
		os.Exit(1)
	}
	defer db.Close()
	client, err := redisadapter.NewClient(ctx, eventCfg.RedisURL)
	if err != nil {
		log.Error("ride events Redis connection failed")
		os.Exit(1)
	}
	defer client.Close()
	worker := usecase.NewRideEventWorker(postgres.NewRideEventRepository(db), redisadapter.NewRideEventBus(client), log, eventCfg.Worker)
	if err := worker.Run(ctx); err != nil {
		log.Error("ride events worker failed", "error", err)
		os.Exit(1)
	}
}
