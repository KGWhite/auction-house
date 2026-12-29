// Command loadtest measures how many players can be online at once. It fills a
// scratch database with players who already have a session, and then behaves
// like that many open browser tabs: every player keeps one HTTPS connection with
// an event stream, browses, switches tabs, and some of them bid.
//
// Every player connects from an own loopback address (127.x.y.z), so the limits
// per address stay switched on. It has to run on the host of the game and reads
// the CPU time and memory of the game's processes from /proc (Linux only).
// How to run it and what it found is in docs/benchmarks.md.
//
// It DELETES all players and auctions of DATABASE_URL, and therefore refuses to
// touch a database with players that it did not create itself.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/auth"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/item"
)

const (
	namePrefix = "load-"
	password   = "load-test-password"
	gold       = 1_000_000
)

type options struct {
	url      string
	ca       string
	players  int
	ramp     float64
	settle   time.Duration
	measure  time.Duration
	bidders  float64
	bidEvery time.Duration
	browse   time.Duration
	hide     time.Duration
	logins   int
	gameCPUs string
}

func main() {
	log.SetFlags(0)
	var o options
	flag.StringVar(&o.url, "url", "https://localhost", "address of the game")
	flag.StringVar(&o.ca, "ca", "", "certificate authority of the game (PEM file)")
	flag.IntVar(&o.players, "players", 500, "players online")
	flag.Float64Var(&o.ramp, "ramp", 150, "players arriving per second")
	flag.DurationVar(&o.settle, "settle", 5*time.Second, "wait between the last arrival and the measurement")
	flag.DurationVar(&o.measure, "measure", 40*time.Second, "length of the measurement; a new auction round starts in the middle")
	flag.Float64Var(&o.bidders, "bidders", 0.2, "share of the players who bid")
	flag.DurationVar(&o.bidEvery, "bid-every", 30*time.Second, "mean time between two bids of one bidder")
	flag.DurationVar(&o.browse, "browse-every", 30*time.Second, "mean time between two filter changes of one player")
	flag.DurationVar(&o.hide, "hide-every", 3*time.Minute, "mean time until a player switches to another tab for about 10 s")
	flag.IntVar(&o.logins, "logins", 0, "measure password logins with this many at a time instead of players online")
	flag.StringVar(&o.gameCPUs, "game-cpus", "0,1", "CPUs the game is confined to, for the CPU usage")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	tokens, err := prepare(ctx, pool, cfg, o.players)
	if err != nil {
		log.Fatalf("prepare: %v", err)
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		log.Fatal(err)
	}
	if o.ca != "" {
		pem, err := os.ReadFile(o.ca)
		if err != nil {
			log.Fatal(err)
		}
		roots.AppendCertsFromPEM(pem)
	}
	r := &run{o: o, tls: &tls.Config{RootCAs: roots, ClientSessionCache: tls.NewLRUClientSessionCache(1)}, frames: map[string]*frame{}, bids: map[bidKey]time.Time{}}
	if o.logins > 0 {
		r.measureLogins(ctx)
		return
	}
	r.measureOnline(ctx, pool, cfg, tokens)
}

// prepare replaces the content of the database: n players, evenly spread over
// the level brackets, and the auctions of the last 25 minutes.
func prepare(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, n int) ([]string, error) {
	var others int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE name NOT LIKE $1`, namePrefix+"%").Scan(&others); err != nil {
		return nil, err
	}
	if others > 0 {
		return nil, fmt.Errorf("the database has %d players that are not from a load test; use an empty one", others)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users, items, auction_rounds CASCADE`); err != nil {
		return nil, err
	}
	brackets := cfg.BracketMax - cfg.BracketMin + 1
	if _, err := pool.Exec(ctx, `INSERT INTO users (name, level, gold_available)
		SELECT $1 || i, GREATEST(1, ($2::int + i % $3::int) * 10 + 5), $4 FROM generate_series(1, $5::int) i`,
		namePrefix, cfg.BracketMin, brackets, gold, n); err != nil {
		return nil, err
	}
	for _, q := range []string{
		`INSERT INTO gold_ledger (user_id, entry_type, delta_available, delta_frozen, ref_type, ref_id)
			SELECT id, 'grant', gold_available, 0, 'seed', id FROM users`,
		`INSERT INTO user_credentials (user_id, password_hash) SELECT id, $1 FROM users`,
	} {
		var args []any
		if strings.Contains(q, "$1") {
			args = append(args, auth.HashPassword(password))
		}
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			return nil, err
		}
	}
	rows, err := pool.Query(ctx, `SELECT id FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	tokens := make([]string, len(ids))
	err = db.InTx(ctx, pool, func(q *db.Queries) error {
		for i, id := range ids {
			if tokens[i], err = auth.CreateSession(ctx, q, id, cfg.SessionTTL); err != nil {
				return err
			}
		}
		_, err := item.SeedTemplates(ctx, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	// As if the worker had been running all along.
	for age := cfg.AuctionMaxDuration - cfg.RefreshInterval; age >= 0; age -= cfg.RefreshInterval {
		if _, err := item.Refresh(ctx, pool, cfg, nil); err != nil {
			return nil, err
		}
		if _, err := pool.Exec(ctx, `UPDATE auctions SET end_at = end_at - $1::bigint * interval '1 ms'
			WHERE round_id = (SELECT max(id) FROM auction_rounds)`, age.Milliseconds()); err != nil {
			return nil, err
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM auctions WHERE end_at <= now()`); err != nil {
		return nil, err
	}
	for _, q := range []string{`VACUUM ANALYZE`, `CHECKPOINT`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			return nil, err
		}
	}
	return tokens, nil
}

func (r *run) measureOnline(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, tokens []string) {
	brackets := cfg.BracketMax - cfg.BracketMin + 1
	ctx, stop := context.WithCancel(ctx)
	var all sync.WaitGroup
	start := time.Now()
	for i, token := range tokens {
		time.Sleep(time.Until(start.Add(time.Duration(float64(i) / r.o.ramp * float64(time.Second)))))
		p := r.newPlayer(i, token, cfg.BracketMin+(i+1)%brackets, rand.Float64() < r.o.bidders)
		all.Go(func() { p.play(ctx) })
	}
	time.Sleep(r.o.settle)

	if _, err := pool.Exec(ctx, `UPDATE auction_rounds SET started_at = now() WHERE id = (SELECT max(id) FROM auction_rounds)`); err != nil {
		log.Fatal(err)
	}
	round := time.AfterFunc(r.o.measure/2, func() {
		if _, err := pool.Exec(ctx, `UPDATE auction_rounds SET started_at = started_at - $1::bigint * interval '1 ms'
			WHERE id = (SELECT max(id) FROM auction_rounds)`, cfg.RefreshInterval.Milliseconds()); err != nil {
			log.Printf("new round: %v", err)
		}
	})
	defer round.Stop()
	before := sample(r.o.gameCPUs)
	r.measuring.Store(true)
	var online, samples int64
	lag := &r.lag
	for end := time.Now().Add(r.o.measure); time.Now().Before(end); samples++ {
		t := time.Now()
		time.Sleep(20 * time.Millisecond)
		lag.add(time.Since(t) - 20*time.Millisecond)
		online += r.online.Load()
	}
	r.measuring.Store(false)
	after := sample(r.o.gameCPUs)
	r.report(before, after, online/samples)
	stop()
	all.Wait()
}
