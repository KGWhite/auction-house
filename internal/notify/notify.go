// Package notify tells every API server which rows have changed, using
// PostgreSQL LISTEN/NOTIFY. A notification only names what changed; receivers
// read the new state from the database.
//
// Notifications are hints and can be lost (a crash between a commit and its
// notification, a dropped LISTEN connection), so receivers must also re-read
// the state from time to time.
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	channel = "auction_house_changes"

	// publishInterval is the minimum time between two notifications of one
	// process. The first change after a quiet period is sent at once; under load
	// all changes of an interval share one notification.
	publishInterval = 50 * time.Millisecond

	// maxPerPayload keeps a payload far below PostgreSQL's limit of 8000 bytes
	// (an id has at most 19 digits, a session 64).
	maxPerPayload = 100

	sendTimeout  = 5 * time.Second
	reconnectMin = 200 * time.Millisecond
	reconnectMax = 5 * time.Second
)

// Change names what changed.
type Change struct {
	Auctions []int64  `json:"a,omitempty"` // price, leader or status
	Users    []int64  `json:"u,omitempty"` // gold, supply or inbox
	Sessions []string `json:"s,omitempty"` // ended sessions, see auth.SessionKey
}

// Publisher collects committed changes and sends them from one goroutine.
//
// It is deliberately not part of the transactions that make the changes:
// PostgreSQL lets only one transaction with a NOTIFY commit at a time in the
// whole cluster, so notifying inside the bid transaction would serialise bids
// on unrelated auctions (measured in docs/benchmarks.md).
type Publisher struct {
	pool   *pgxpool.Pool
	logger *log.Logger
	wake   chan struct{}

	mu       sync.Mutex
	auctions map[int64]struct{}
	users    map[int64]struct{}
	sessions map[string]struct{}
}

// NewPublisher creates a Publisher. Nothing is sent until Run is called.
func NewPublisher(pool *pgxpool.Pool, logger *log.Logger) *Publisher {
	p := &Publisher{pool: pool, logger: logger, wake: make(chan struct{}, 1)}
	p.take()
	return p
}

// Publish announces a committed change. It never blocks on the database. A nil
// Publisher ignores the change.
func (p *Publisher) Publish(c Change) {
	if p == nil {
		return
	}
	p.mu.Lock()
	for _, id := range c.Auctions {
		p.auctions[id] = struct{}{}
	}
	for _, id := range c.Users {
		p.users[id] = struct{}{}
	}
	for _, s := range c.Sessions {
		p.sessions[s] = struct{}{}
	}
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Run sends the published changes until ctx ends, and then once more what is
// still waiting.
func (p *Publisher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			p.flush()
			return
		case <-p.wake:
		}
		p.flush()
		select {
		case <-ctx.Done():
		case <-time.After(publishInterval):
		}
	}
}

func (p *Publisher) flush() {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	for _, c := range split(p.take()) {
		payload, err := json.Marshal(c)
		if err == nil {
			_, err = p.pool.Exec(ctx, "SELECT pg_notify($1, $2)", channel, string(payload))
		}
		if err != nil {
			// Not retried: receivers catch up with their periodic re-read.
			p.logger.Printf("notify: %v", err)
			return
		}
	}
}

// take returns the collected changes and starts a new collection.
func (p *Publisher) take() Change {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := Change{Auctions: keys(p.auctions), Users: keys(p.users), Sessions: keys(p.sessions)}
	p.auctions, p.users, p.sessions = map[int64]struct{}{}, map[int64]struct{}{}, map[string]struct{}{}
	return c
}

func keys[K comparable](m map[K]struct{}) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// split divides c into changes that each fit into one payload.
func split(c Change) []Change {
	var out []Change
	for len(c.Auctions)+len(c.Users)+len(c.Sessions) > 0 {
		var part Change
		room := maxPerPayload
		part.Auctions, c.Auctions, room = cut(c.Auctions, room)
		part.Users, c.Users, room = cut(c.Users, room)
		part.Sessions, c.Sessions, _ = cut(c.Sessions, room)
		out = append(out, part)
	}
	return out
}

func cut[T any](s []T, room int) (head, tail []T, left int) {
	n := min(len(s), room)
	return s[:n], s[n:], room - n
}

// Listen calls onChange for every notification until ctx ends, reconnecting as
// needed. onConnect runs each time listening has started: anything published
// before that moment was missed.
func Listen(ctx context.Context, cfg *pgx.ConnConfig, logger *log.Logger, onConnect func(), onChange func(Change)) {
	delay := reconnectMin
	for ctx.Err() == nil {
		err := listenOnce(ctx, cfg, func() { delay = reconnectMin; onConnect() }, onChange)
		if ctx.Err() != nil {
			return
		}
		logger.Printf("listen: %v (reconnecting in %s)", err, delay)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		delay = min(2*delay, reconnectMax)
	}
}

func listenOnce(ctx context.Context, cfg *pgx.ConnConfig, onConnect func(), onChange func(Change)) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx, "LISTEN "+channel); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	onConnect()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait: %w", err)
		}
		var c Change
		if err := json.Unmarshal([]byte(n.Payload), &c); err != nil {
			return fmt.Errorf("payload %q: %w", n.Payload, err)
		}
		onChange(c)
	}
}
