package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"auctionhouse/internal/auction"
	"auctionhouse/internal/auth"
	"auctionhouse/internal/db"
	"auctionhouse/internal/notify"
)

// Session cookie names. Outside dev the cookie is Secure, and the __Host-
// prefix makes browsers refuse a copy planted by another subdomain or over HTTP.
const (
	SessionCookie    = "__Host-ah_session"
	DevSessionCookie = "ah_session"
)

func (s *Server) sessionCookieName() string {
	if s.cfg.IsDev() {
		return DevSessionCookie
	}
	return SessionCookie
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.sessionCookieName(),
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !s.cfg.IsDev(),
		SameSite: http.SameSiteLaxMode,
	})
}

type credentialsRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentialsRequest, bool) {
	var req credentialsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", `body must be {"name": <string>, "password": <string>}`)
		return req, false
	}
	return req, true
}

func toUserJSON(u db.User) userJSON {
	return userJSON{ID: u.ID, Name: u.Name, Level: int(u.Level), LevelBracket: auction.Bracket(int(u.Level))}
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.takeAuthAttempt(w, r) {
		return
	}
	req, ok := readCredentials(w, r)
	if !ok {
		return
	}
	// Taken in advance, so that parallel requests cannot slip past the limit, but
	// a refused name or password does not count as a new player.
	ip := s.clientIP(r)
	if wait, ok := s.limits.register.Take(ip); !ok {
		writeLimited(w, wait, "too_many_registrations", "too many new players from this address, try again later")
		return
	}
	u, token, err := s.auth.Register(r.Context(), req.Name, req.Password)
	if err != nil {
		s.limits.register.Return(ip)
		s.writeAuthError(w, err)
		return
	}
	s.setSessionCookie(w, token, int(s.cfg.SessionTTL.Seconds()))
	writeJSON(w, http.StatusCreated, map[string]any{"player": toUserJSON(u)})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.takeAuthAttempt(w, r) {
		return
	}
	req, ok := readCredentials(w, r)
	if !ok {
		return
	}
	u, token, err := s.auth.Login(r.Context(), req.Name, req.Password)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.setSessionCookie(w, token, int(s.cfg.SessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"player": toUserJSON(u)})
}

// changePassword looks only at the session cookie: the development header does
// not let anyone change another player's password.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	if !s.takeAuthAttempt(w, r) {
		return
	}
	id, err := s.sessionUserID(r)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if id == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "log in first")
		return
	}
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", `body must be {"current_password": <string>, "new_password": <string>}`)
		return
	}
	token, ended, err := s.auth.ChangePassword(r.Context(), id, req.Current, req.New)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		// Not 401: the session itself is fine.
		writeError(w, http.StatusForbidden, "wrong_password", "the current password is wrong")
		return
	}
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	// This browser's other tabs still stream on the replaced session. If they were
	// told now, they might ask who they are before the browser has the new cookie,
	// and show the login form. The periodic session check ends those streams.
	if c, err := r.Cookie(s.sessionCookieName()); err == nil {
		own := auth.SessionKey(c.Value)
		ended = slices.DeleteFunc(ended, func(key string) bool { return key == own })
	}
	s.pub.Publish(notify.Change{Sessions: ended})
	s.setSessionCookie(w, token, int(s.cfg.SessionTTL.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.sessionCookieName()); err == nil {
		if err := s.auth.Logout(r.Context(), c.Value); err != nil {
			s.internalError(w, err)
			return
		}
		s.pub.Publish(notify.Change{Sessions: []string{auth.SessionKey(c.Value)}})
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

type sessionJSON struct {
	Player  *userJSON `json:"player"` // null when not logged in
	DevMode bool      `json:"dev_mode"`
}

// getSession tells the frontend who is logged in. It looks only at the
// session cookie, never at the development header.
func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	out := sessionJSON{DevMode: s.cfg.IsDev()}
	id, err := s.sessionUserID(r)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if id != 0 {
		u, err := s.queries.GetUser(r.Context(), id)
		if err != nil {
			s.internalError(w, err)
			return
		}
		p := toUserJSON(u)
		out.Player = &p
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "invalid_name", "the name must be 2-20 letters, digits, '-' or '_'")
	case errors.Is(err, auth.ErrInvalidPassword):
		writeError(w, http.StatusBadRequest, "invalid_password", "the password must have at least 8 characters and at most 256 bytes")
	case errors.Is(err, auth.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "this name is already taken")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "wrong name or password")
	case errors.Is(err, auth.ErrTooManyAttempts):
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many login attempts, try again later")
	case errors.Is(err, auth.ErrBusy):
		writeError(w, http.StatusServiceUnavailable, "server_busy", "too many logins in progress, try again")
	default:
		s.internalError(w, err)
	}
}
