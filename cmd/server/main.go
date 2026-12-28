// Command server runs the HTTP API.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/httpapi"
	"auctionhouse/internal/notify"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	pub := notify.NewPublisher(pool, log.Default())
	svc := auction.NewService(pool, auction.RulesFromConfig(cfg), pub)
	api := httpapi.New(cfg, pool, svc, pub, log.Default())
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// The publisher outlives the last request, so that no accepted bid goes unannounced.
	pubCtx, stopPub := context.WithCancel(context.Background())
	var background sync.WaitGroup
	background.Go(func() { pub.Run(pubCtx) })
	background.Go(func() { api.Run(ctx) })
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("server: listening on %s (APP_ENV=%s)", cfg.HTTPAddr, cfg.AppEnv)
	if cfg.IsDev() {
		log.Printf("server: WARNING: APP_ENV=dev lets anyone act as any player through the %s header; never expose this server publicly", httpapi.DevUserHeader)
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
	stopPub()
	background.Wait()
	log.Println("server: stopped")
}
