package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"forum/internal/api"
	"forum/internal/config"
	"forum/internal/db"
	"forum/internal/store"
)

func main() {
	config.LoadDotEnv(".env")
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	migDir := "migrations"
	if _, err := os.Stat(migDir); err != nil {
		if exe, err2 := os.Executable(); err2 == nil {
			migDir = filepath.Join(filepath.Dir(exe), "migrations")
		}
	}
	if err := db.Migrate(context.Background(), pool, migDir); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	st := store.New(pool)
	if err := st.SeedAdmin(context.Background(), cfg.AdminName, cfg.AdminPassword); err != nil {
		log.Fatalf("seed admin: %v", err)
	}

	srv := api.New(st)
	log.Printf("forum api listening on %s", cfg.ListenAddr)
	if err := http.ListenAndServe(cfg.ListenAddr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}
