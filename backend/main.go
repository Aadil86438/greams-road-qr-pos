package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := LoadConfig(".env")

	initCtx, initCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer initCancel()

	db, err := InitDatabase(initCtx, cfg)
	if err != nil {
		slog.Error("database initialization failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			slog.Error("database close error", "error", closeErr)
		}
	}()

	if err := SeedDatabase(initCtx, db, cfg.DemoMode); err != nil {
		slog.Error("database seed failed", "error", err)
		os.Exit(1)
	}

	wsHub := NewWSHub(cfg.AllowedOrigins)
	app := NewApp(cfg, db, wsHub)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	go wsHub.StartOutboxDispatcher(bgCtx, db)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		slog.Info("starting Fruit Shop on Greams Road backend",
			"port", cfg.Port,
			"env", cfg.AppEnv,
			"demoMode", cfg.DemoMode,
		)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server failed", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down backend gracefully")
	bgCancel()

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Error("graceful shutdown error", "najeeb changed this now aadil changed", "error", err)
	}
}
