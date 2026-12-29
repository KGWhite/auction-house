// Package auth registers players and identifies them by server-side sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/wallet"
)

const (
	minNameRunes     = 2
	maxNameRunes     = 20
	minPasswordRunes = 8
	maxPasswordBytes = 256

	// hashWait is how long a login may queue for a password hashing slot.
	hashWait = 5 * time.Second

	uniqueViolation = "23505"
)

var (
	ErrInvalidName        = errors.New("auth: invalid player name")
	ErrInvalidPassword    = errors.New("auth: password does not meet the length limits")
	ErrNameTaken          = errors.New("auth: player name already taken")
	ErrInvalidCredentials = errors.New("auth: wrong name or password")
	ErrTooManyAttempts    = errors.New("auth: too many login attempts for this name")
	ErrNoSuchPlayer       = errors.New("auth: no player with this name")
	ErrBusy               = errors.New("auth: too many logins in progress")
)

// Service implements registration, login and session checks.
type Service struct {
	pool          *pgxpool.Pool
	sessionTTL    time.Duration
	startingLevel int
	startingGold  int64

	// throttle counts per player name, changeThrottle per player id.
	throttle       *loginThrottle
	changeThrottle *loginThrottle
	// hashSlots bounds concurrent password hashing, which is deliberately
	// expensive, so a burst of logins cannot take every CPU away from bidding.
	hashSlots chan struct{}
}

// NewService creates a Service.
func NewService(pool *pgxpool.Pool, cfg config.Config) *Service {
	return &Service{
		pool:           pool,
		sessionTTL:     cfg.SessionTTL,
		startingLevel:  cfg.StartingLevel,
		startingGold:   cfg.StartingGold,
		throttle:       newLoginThrottle(),
		changeThrottle: newLoginThrottle(),
		hashSlots:      make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)),
	}
}

// Register creates a player with the configured level and gold, logs them in
// and returns the session token.
func (s *Service) Register(ctx context.Context, name, password string) (db.User, string, error) {
	name, ok := cleanName(name)
	if !ok {
		return db.User{}, "", ErrInvalidName
	}
	if !validPassword(password) {
		return db.User{}, "", ErrInvalidPassword
	}
	// Hash before the transaction so that no connection is held meanwhile.
	var hash string
	if err := s.withHashSlot(ctx, func() { hash = HashPassword(password) }); err != nil {
		return db.User{}, "", err
	}

	var user db.User
	var token string
	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		created, err := q.CreateUser(ctx, db.CreateUserParams{Name: name, Level: int32(s.startingLevel)})
		if err != nil {
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == uniqueViolation {
				return ErrNameTaken
			}
			return fmt.Errorf("create user: %w", err)
		}
		if _, err := q.CreateCredentials(ctx, db.CreateCredentialsParams{UserID: created.ID, PasswordHash: hash}); err != nil {
			return fmt.Errorf("create credentials: %w", err)
		}
		if s.startingGold > 0 {
			if err := wallet.Grant(ctx, q, created.ID, s.startingGold, created.ID); err != nil {
				return fmt.Errorf("grant starting gold: %w", err)
			}
		}
		if user, err = q.GetUser(ctx, created.ID); err != nil {
			return fmt.Errorf("load user: %w", err)
		}
		token, err = CreateSession(ctx, q, created.ID, s.sessionTTL)
		return err
	})
	if err != nil {
		return db.User{}, "", err
	}
	return user, token, nil
}

// Login checks the password and returns the player and a new session token.
func (s *Service) Login(ctx context.Context, name, password string) (db.User, string, error) {
	name, ok := cleanName(name)
	if !ok || len(password) > maxPasswordBytes {
		return db.User{}, "", ErrInvalidCredentials
	}
	key := strings.ToLower(name)
	if !s.throttle.take(key) {
		return db.User{}, "", ErrTooManyAttempts
	}
	q := db.New(s.pool)
	cred, err := q.GetCredentialsByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		// Player names are public (top bidders), so answering faster for an
		// unknown name gives nothing away.
		return db.User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return db.User{}, "", fmt.Errorf("load credentials: %w", err)
	}
	var match bool
	var verifyErr error
	if err := s.withHashSlot(ctx, func() { match, verifyErr = verifyPassword(password, cred.PasswordHash) }); err != nil {
		return db.User{}, "", err
	}
	if verifyErr != nil {
		return db.User{}, "", fmt.Errorf("user %d: %w", cred.UserID, verifyErr)
	}
	if !match {
		return db.User{}, "", ErrInvalidCredentials
	}
	s.throttle.succeeded(key)

	user, err := q.GetUser(ctx, cred.UserID)
	if err != nil {
		return db.User{}, "", fmt.Errorf("load user: %w", err)
	}
	// The password may have been changed since it was read above. Such a login
	// must not leave a session behind that the change has not ended.
	token, h := newToken()
	n, err := q.CreateSessionForPassword(ctx, db.CreateSessionForPasswordParams{
		TokenHash: h[:], TtlMs: s.sessionTTL.Milliseconds(), UserID: user.ID, PasswordHash: cred.PasswordHash,
	})
	if err != nil {
		return db.User{}, "", fmt.Errorf("create session: %w", err)
	}
	if n == 0 {
		return db.User{}, "", ErrInvalidCredentials
	}
	return user, token, nil
}

// ChangePassword replaces the password of a logged in player who knows the
// current one. All sessions end, so that whoever holds a stolen password or
// cookie is out, and the caller gets a new one. ended has the keys of the ended
// sessions.
func (s *Service) ChangePassword(ctx context.Context, userID int64, current, password string) (token string, ended []string, err error) {
	if !validPassword(password) {
		return "", nil, ErrInvalidPassword
	}
	if len(current) > maxPasswordBytes {
		return "", nil, ErrInvalidCredentials
	}
	key := strconv.FormatInt(userID, 10)
	if !s.changeThrottle.take(key) {
		return "", nil, ErrTooManyAttempts
	}
	old, err := db.New(s.pool).GetPasswordHash(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrInvalidCredentials
	}
	if err != nil {
		return "", nil, fmt.Errorf("load credentials: %w", err)
	}
	var match bool
	var verifyErr error
	var hash string
	if err := s.withHashSlot(ctx, func() {
		if match, verifyErr = verifyPassword(current, old); match {
			hash = HashPassword(password)
		}
	}); err != nil {
		return "", nil, err
	}
	if verifyErr != nil {
		return "", nil, fmt.Errorf("user %d: %w", userID, verifyErr)
	}
	if !match {
		return "", nil, ErrInvalidCredentials
	}
	s.changeThrottle.succeeded(key)

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		n, err := q.ReplacePasswordHash(ctx, db.ReplacePasswordHashParams{UserID: userID, OldHash: old, NewHash: hash})
		if err != nil {
			return fmt.Errorf("replace password: %w", err)
		}
		if n == 0 { // changed by someone else in the meantime
			return ErrInvalidCredentials
		}
		if ended, err = endAllSessions(ctx, q, userID); err != nil {
			return err
		}
		token, err = CreateSession(ctx, q, userID, s.sessionTTL)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return token, ended, nil
}

// ResetPassword gives the named player a new random password and ends all their
// sessions. It is for operators: it does not ask for the current password.
func ResetPassword(ctx context.Context, pool *pgxpool.Pool, name string) (user db.User, password string, ended []string, err error) {
	clean, ok := cleanName(name)
	if !ok {
		return db.User{}, "", nil, ErrInvalidName
	}
	password = rand.Text() // 128 bits or more
	hash := HashPassword(password)
	err = db.InTx(ctx, pool, func(q *db.Queries) error {
		if user, err = q.GetUserByName(ctx, clean); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoSuchPlayer
			}
			return fmt.Errorf("load user: %w", err)
		}
		if err := q.SetPasswordHash(ctx, db.SetPasswordHashParams{UserID: user.ID, PasswordHash: hash}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		ended, err = endAllSessions(ctx, q, user.ID)
		return err
	})
	if err != nil {
		return db.User{}, "", nil, err
	}
	return user, password, ended, nil
}

// endAllSessions must run after the password has been replaced in the same
// transaction: a login still in progress then either has its session ended here
// or notices the new password.
func endAllSessions(ctx context.Context, q *db.Queries, userID int64) ([]string, error) {
	hashes, err := q.DeleteUserSessions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("delete sessions: %w", err)
	}
	keys := make([]string, len(hashes))
	for i, h := range hashes {
		keys[i] = hex.EncodeToString(h)
	}
	return keys, nil
}

// Logout ends the session of token; an unknown token is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	h := hashToken(token)
	if err := db.New(s.pool).DeleteSession(ctx, h[:]); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// Authenticate returns the player id of a session token, or 0 when the token
// is unknown or expired. It is one primary key lookup, which does not show up in
// bid latency (docs/benchmarks.md), so there is no cache to keep in step with
// logouts.
func (s *Service) Authenticate(ctx context.Context, token string) (int64, error) {
	h := hashToken(token)
	id, err := db.New(s.pool).GetSessionUser(ctx, h[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("load session: %w", err)
	}
	return id, nil
}

// CreateSession stores a new session and returns its token. The token itself
// is not recoverable from the database.
func CreateSession(ctx context.Context, q *db.Queries, userID int64, ttl time.Duration) (string, error) {
	token, h := newToken()
	if err := q.CreateSession(ctx, db.CreateSessionParams{TokenHash: h[:], UserID: userID, TtlMs: ttl.Milliseconds()}); err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

func newToken() (token string, hash [sha256.Size]byte) {
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, hashToken(token)
}

// SessionKey identifies the session of token without giving access to it.
func SessionKey(token string) string {
	h := hashToken(token)
	return hex.EncodeToString(h[:])
}

// EndedSessions returns those of the given session keys whose session has been
// logged out or has expired.
func (s *Service) EndedSessions(ctx context.Context, keys []string) ([]string, error) {
	hashes := make([][]byte, 0, len(keys))
	for _, k := range keys {
		h, err := hex.DecodeString(k)
		if err != nil {
			return nil, fmt.Errorf("session key: %w", err)
		}
		hashes = append(hashes, h)
	}
	rows, err := db.New(s.pool).ListValidSessions(ctx, hashes)
	if err != nil {
		return nil, fmt.Errorf("list valid sessions: %w", err)
	}
	valid := make(map[string]bool, len(rows))
	for _, h := range rows {
		valid[hex.EncodeToString(h)] = true
	}
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return valid[k] }), nil
}

// hashToken needs no salt or slow hash: tokens are 256 random bits.
func hashToken(token string) [sha256.Size]byte { return sha256.Sum256([]byte(token)) }

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= minPasswordRunes && len(password) <= maxPasswordBytes
}

func (s *Service) withHashSlot(ctx context.Context, fn func()) error {
	timeout := time.NewTimer(hashWait)
	defer timeout.Stop()
	select {
	case s.hashSlots <- struct{}{}:
	case <-timeout.C:
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.hashSlots }()
	fn()
	return nil
}

// cleanName normalises a player name (so that full-width and composed forms of
// the same text are one name) and reports whether it is acceptable.
func cleanName(name string) (string, bool) {
	name = norm.NFKC.String(strings.TrimSpace(name))
	n := utf8.RuneCountInString(name)
	if n < minNameRunes || n > maxNameRunes {
		return "", false
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return "", false
		}
	}
	return name, true
}
