package main

import (
	"context"
	"log"
	"math/rand"
	"net/http"
	"time"

	"github.com/akive/jangolova/backend/internal/config"
	"github.com/akive/jangolova/backend/internal/data"
	"github.com/akive/jangolova/backend/internal/httpapi"
	"github.com/akive/jangolova/backend/internal/push"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	rand.Seed(time.Now().UnixNano())

	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	store := data.NewStore(pool)
	broadcaster := push.NewBroadcaster(cfg.RelayBaseURL)
	server := httpapi.NewServer(store, cfg.DefaultRadius, cfg, broadcaster)

	log.Printf("API listening on :%s\n", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, server.Routes()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
