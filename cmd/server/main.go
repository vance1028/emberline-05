package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ejina/ess-ops/internal/app"
	"github.com/ejina/ess-ops/internal/config"
	"github.com/ejina/ess-ops/internal/httpapi"
	"github.com/ejina/ess-ops/internal/scheduler"
	"github.com/ejina/ess-ops/internal/store"
)

const version = "1.0.0"

func main() {
	cfg := config.Load()
	st, err := store.New(cfg.DataFile, time.Now)
	if err != nil {
		log.Fatalf("store init: %v", err)
	}
	svc := app.New(st, time.Now)
	sched := scheduler.New(st, time.Now, cfg.SLAInterval, cfg.StockInterval)
	mux := httpapi.NewRouter(svc)
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("ess-ops %s listening on %s (data=%s)", version, cfg.HTTPAddr, cfg.DataFile)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()
	go sched.Run(ctx)
	<-ctx.Done()
	log.Println("shutdown signal received")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
