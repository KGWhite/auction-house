package auth

import (
	"sync"
	"time"
)

const (
	maxLoginAttempts = 10
	loginWindow      = 5 * time.Minute
	throttleMax      = 100_000
)

// loginThrottle limits password guesses per player (name or id) within this process.
type loginThrottle struct {
	mu       sync.Mutex
	attempts map[string]loginAttempts
}

type loginAttempts struct {
	count int
	reset time.Time
}

func newLoginThrottle() *loginThrottle {
	return &loginThrottle{attempts: make(map[string]loginAttempts)}
}

// take counts an attempt before the password is checked, so parallel guesses
// cannot slip past the limit. It reports false when the limit is reached.
func (t *loginThrottle) take(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	a := t.attempts[name]
	if !now.Before(a.reset) {
		if len(t.attempts) >= throttleMax {
			clear(t.attempts)
		}
		a = loginAttempts{reset: now.Add(loginWindow)}
	}
	if a.count >= maxLoginAttempts {
		return false
	}
	a.count++
	t.attempts[name] = a
	return true
}

// succeeded forgets the attempts of a name after a correct password.
func (t *loginThrottle) succeeded(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.attempts, name)
}
