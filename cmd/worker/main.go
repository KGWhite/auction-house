// Command worker runs the background jobs: settling ended auctions every
// SETTLE_INTERVAL, creating a new auction round every REFRESH_INTERVAL and
// deleting expired sessions. Several workers may run at once; every job is safe
// under concurrency.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/item"
	"auctionhouse/internal/notify"
)

// How often the refresh job checks whether a round is due. The decision itself
// is made by the database against REFRESH_INTERVAL.
const refreshPoll = time.Second

// Expired sessions are already refused; deleting them only reclaims space.
const sessionCleanupInterval = time.Hour

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("worker: ")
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
	pubCtx, stopPub := context.WithCancel(context.Background())
	published := make(chan struct{})
	go func() {
		defer close(published)
		pub.Run(pubCtx)
	}()
	svc := auction.NewService(pool, auction.RulesFromConfig(cfg), pub)
	log.Printf("started: settle every %s (batch %d), refresh every %s", cfg.SettleInterval, cfg.SettleBatchSize, cfg.RefreshInterval)

	done := make(chan struct{}, 3)
	go func() {
		defer func() { done <- struct{}{} }()
		settleLoop(ctx, svc, cfg)
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		refreshLoop(ctx, pool, cfg)
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		sessionCleanupLoop(ctx, pool)
	}()
	<-ctx.Done()
	for range cap(done) {
		<-done
	}
	stopPub()
	<-published
	log.Println("stopped")
}

func settleLoop(ctx context.Context, svc *auction.Service, cfg config.Config) {
	ticker := time.NewTicker(cfg.SettleInterval)
	defer ticker.Stop()
	for {
		// Drain: keep going while full batches come back.
		for ctx.Err() == nil {
			stats, err := svc.SettleDue(ctx, cfg.SettleBatchSize)
			if err != nil && ctx.Err() == nil {
				log.Printf("settle: %v", err)
			}
			if stats.Settled+stats.Expired > 0 {
				log.Printf("settled %d, expired %d, skipped %d", stats.Settled, stats.Expired, stats.Skipped)
			}
			if err != nil || stats.Found < cfg.SettleBatchSize {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func refreshLoop(ctx context.Context, pool *pgxpool.Pool, cfg config.Config) {
	ticker := time.NewTicker(refreshPoll)
	defer ticker.Stop()
	for {
		res, created, err := item.RefreshIfDue(ctx, pool, cfg, nil)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Printf("refresh: %v", err)
		case created:
			log.Printf("refresh: round %d with %d auctions", res.RoundID, res.Auctions)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sessionCleanupLoop(ctx context.Context, pool *pgxpool.Pool) {
	ticker := time.NewTicker(sessionCleanupInterval)
	defer ticker.Stop()
	for {
		n, err := db.New(pool).DeleteExpiredSessions(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Printf("session cleanup: %v", err)
		case n > 0:
			log.Printf("session cleanup: deleted %d expired sessions", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
