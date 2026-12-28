// Command seed inserts the item templates and the first auction round. With
// APP_ENV=dev it also creates six players with 10000 gold each (granted through
// the ledger) and a well-known password; anywhere else those accounts would be
// an open door, so they are skipped. Running it again only adds what is missing.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"

	"auctionhouse/internal/auth"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/item"
	"auctionhouse/internal/wallet"
)

type player struct {
	name  string
	level int32
}

var players = []player{
	{"阿爾文", 5},
	{"貝拉", 14},
	{"卡爾", 23},
	{"黛安", 24},
	{"艾倫", 37},
	{"菲歐娜", 48},
}

const (
	startingGold = 10000
	devPassword  = "auction-dev"
)

func main() {
	log.SetFlags(0)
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

	var newPlayers, newTemplates int
	err = db.InTx(ctx, pool, func(q *db.Queries) error {
		if cfg.IsDev() {
			for _, p := range players {
				created, err := seedPlayer(ctx, q, p)
				if err != nil {
					return fmt.Errorf("player %s: %w", p.name, err)
				}
				if created {
					newPlayers++
				}
			}
		}
		newTemplates, err = item.SeedTemplates(ctx, q)
		return err
	})
	if err != nil {
		log.Fatalf("seed: %v", err)
	}
	if cfg.IsDev() {
		log.Printf("seed: created %d players; all %d seed players log in with password %q", newPlayers, len(players), devPassword)
	} else {
		log.Printf("seed: APP_ENV=%s, no players created", cfg.AppEnv)
	}
	if newTemplates == 0 {
		log.Println("seed: item templates already exist")
		return
	}
	res, err := item.Refresh(ctx, pool, cfg, nil)
	if err != nil {
		log.Fatalf("seed refresh: %v", err)
	}
	log.Printf("seed: %d templates, round %d with %d auctions", newTemplates, res.RoundID, res.Auctions)
}

// seedPlayer creates the player if needed and makes sure they have a password
// (databases seeded before passwords existed have players without one).
func seedPlayer(ctx context.Context, q *db.Queries, p player) (created bool, err error) {
	u, err := q.GetUserByName(ctx, p.name)
	if errors.Is(err, pgx.ErrNoRows) {
		created = true
		if u, err = q.CreateUser(ctx, db.CreateUserParams{Name: p.name, Level: p.level}); err != nil {
			return false, err
		}
		if err := wallet.Grant(ctx, q, u.ID, startingGold, u.ID); err != nil {
			return false, err
		}
	}
	if err != nil {
		return false, err
	}
	_, err = q.CreateCredentials(ctx, db.CreateCredentialsParams{UserID: u.ID, PasswordHash: auth.HashPassword(devPassword)})
	return created, err
}
