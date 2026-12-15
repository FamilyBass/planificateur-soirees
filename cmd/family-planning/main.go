package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"family-planning/frontend"
	"family-planning/internal/auth"
	"family-planning/internal/config"
	"family-planning/internal/database"
	"family-planning/internal/handlers"
	"family-planning/internal/models"
)

func main() {
	envFile := os.Getenv("FAMILY_PLANNING_ENV_FILE")
	if envFile == "" {
		envFile = ".env"
	}
	if err := config.LoadDotEnv(envFile); err != nil {
		log.Fatalf("lecture de %s : %v", envFile, err)
	}
	cfg := config.Load()
	flag.StringVar(&cfg.Addr, "addr", cfg.Addr, "adresse d'écoute")
	flag.StringVar(&cfg.DBPath, "db", cfg.DBPath, "chemin de la base SQLite")
	flag.Parse()

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("base de données : %v", err)
	}
	defer db.Close()

	store := models.NewStore(db)
	if err := auth.Bootstrap(store, cfg.AdminEmail, cfg.AdminPassword, cfg.AdminPseudo); err != nil {
		log.Fatalf("bootstrap admin : %v", err)
	}
	_ = store.PurgeExpiredSessions()

	mgr := &auth.Manager{Store: store, Secret: cfg.SessionSecret, Secure: cfg.SecureCookies, Domain: cfg.CookieDomain}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handlers.NewServer(store, mgr, frontend.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Family Planning écoute sur %s (db: %s)", cfg.Addr, cfg.DBPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
