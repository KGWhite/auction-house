// Package httpapi exposes the auction house over HTTP/JSON.
package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/auth"
	"auctionhouse/internal/config"
	"auctionhouse/internal/db"
	"auctionhouse/internal/notify"
)

// DevUserHeader lets a request act as any player, in development mode only.
const DevUserHeader = "X-Dev-User-Id"

// Server wires the HTTP handlers to the domain services.
type Server struct {
	handler http.Handler

	cfg     config.Config
	pool    *pgxpool.Pool
	auction *auction.Service
	auth    *auth.Service
	queries *db.Queries
	pub     *notify.Publisher
	live    *liveHub
	limits  limits
	stats   requestStats
	logger  *log.Logger
}

// New builds the HTTP handler. Development-only routes (/api/users and
// /api/dev/*) are registered only when cfg.AppEnv is "dev"; outside dev the
// session cookie is the only way to act as a player. Changes made by the
// handlers are announced through pub, which may be nil. Event streams receive
// changes only while Run is running.
func New(cfg config.Config, pool *pgxpool.Pool, svc *auction.Service, pub *notify.Publisher, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{cfg: cfg, pool: pool, auction: svc, auth: auth.NewService(pool, cfg), queries: db.New(pool), pub: pub, live: newLiveHub(cfg.LivePerIP), limits: newLimits(cfg), logger: logger}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /stats", s.getStats)
	mux.HandleFunc("GET /api/auctions", s.listAuctions)
	mux.HandleFunc("GET /api/auctions/{id}", s.getAuction)
	mux.HandleFunc("POST /api/auctions/{id}/bids", s.placeBid)
	mux.HandleFunc("POST /api/auctions/{id}/settle", s.settleAuctionNow)
	mux.HandleFunc("GET /api/events", s.streamEvents)
	mux.HandleFunc("GET /api/session", s.getSession)
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.getMe)
	mux.HandleFunc("POST /api/me/password", s.changePassword)
	mux.HandleFunc("POST /api/me/supply", s.claimSupply)
	mux.HandleFunc("GET /api/me/roster", s.getRoster)
	mux.HandleFunc("PUT /api/me/equipment/{id}", s.wearEquipment)
	mux.HandleFunc("DELETE /api/me/slaves/{id}/equipment", s.takeOffAll)
	mux.HandleFunc("POST /api/me/items/{id}/sale", s.sellItem)
	mux.HandleFunc("GET /api/me/dungeon", s.getDungeon)
	mux.HandleFunc("PUT /api/me/dungeon/team", s.saveTeam)
	mux.HandleFunc("POST /api/me/dungeon/fights", s.fightFloor)
	mux.HandleFunc("POST /api/me/dungeon/expeditions", s.startExpedition)
	mux.HandleFunc("POST /api/me/dungeon/starter", s.takeStarter)
	mux.HandleFunc("GET /api/me/inbox", s.getInbox)
	mux.HandleFunc("GET /api/me/ledger", s.getLedger)
	if cfg.IsDev() {
		mux.HandleFunc("GET /api/users", s.listUsers)
		mux.HandleFunc("POST /api/dev/refresh", s.devRefresh)
	}
	mux.HandleFunc("/api/", noSuchEndpoint)
	// The session cookie is sent automatically by browsers, so state-changing
	// requests from other origins must be refused.
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request refused")
	}))
	s.handler = s.middleware(s.limitRequests(csrf.Handler(mux)))
	return s
}

func noSuchEndpoint(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				s.logger.Printf("panic: %v\n%s", v, debug.Stack())
				if !rec.wrote {
					writeError(rec, http.StatusInternalServerError, "internal_error", "internal error")
				}
			}
			took := time.Since(start)
			s.stats.record(time.Now(), r, rec.status, took)
			s.logger.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, took.Round(time.Microsecond))
		}()
		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status, r.wrote = code, true
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.ResponseWriter.Write(b)
}

// Unwrap gives http.ResponseController access to flushing and deadlines.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// impersonating reports whether the request acts through the development header.
func (s *Server) impersonating(r *http.Request) bool {
	return s.cfg.IsDev() && strings.TrimSpace(r.Header.Get(DevUserHeader)) != ""
}

// viewerID returns the acting player's id, or 0 for an anonymous request. In
// development mode the dev header, when present, wins over the session.
func (s *Server) viewerID(r *http.Request) (int64, error) {
	if s.impersonating(r) {
		id, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get(DevUserHeader)), 10, 64)
		if err != nil || id <= 0 {
			return 0, nil
		}
		return id, nil
	}
	return s.sessionUserID(r)
}

// sessionUserID returns the player id of the session cookie, or 0 without a
// valid session.
func (s *Server) sessionUserID(r *http.Request) (int64, error) {
	c, err := r.Cookie(s.sessionCookieName())
	if err != nil {
		return 0, nil
	}
	return s.auth.Authenticate(r.Context(), c.Value)
}

// requireUser returns the acting player id, or writes an error and returns false.
func (s *Server) requireUser(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := s.viewerID(r)
	if err != nil {
		s.internalError(w, err)
		return 0, false
	}
	if id == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "log in first")
		return 0, false
	}
	return id, true
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	MinNextBid *int64 `json:"min_next_bid,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
