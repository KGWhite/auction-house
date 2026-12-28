package httpapi

import "time"

// SetCheckPlayers shortens the interval of the session check. Call it before Run.
func (s *Server) SetCheckPlayers(d time.Duration) { s.live.checkPlayers = d }
