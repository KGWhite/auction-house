// Command resetpw gives a player who forgot their password a new random one and
// ends their sessions. There is no e-mail address to send a reset link to, so an
// operator has to make sure that the request comes from the player.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"auctionhouse/internal/auth"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/notify"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 || os.Args[1] == "" {
		log.Fatal("usage: resetpw PLAYER_NAME")
	}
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

	user, password, ended, err := auth.ResetPassword(ctx, pool, os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	// Close the event streams of the ended sessions now. Run sends what has been
	// published before it returns.
	pub := notify.NewPublisher(pool, log.Default())
	pub.Publish(notify.Change{Sessions: ended})
	done, cancel := context.WithCancel(ctx)
	cancel()
	pub.Run(done)

	fmt.Printf("player:       %s (id %d)\n", user.Name, user.ID)
	fmt.Printf("new password: %s\n", password)
	fmt.Printf("ended %d session(s); ask the player to change the password after logging in\n", len(ended))
}
