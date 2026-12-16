package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

const (
	// SessionCookieName is the HTTP-only cookie holding the session id.
	SessionCookieName = "hub_session"
	// SessionTTL is the default session lifetime (30 days).
	SessionTTL = 30 * 24 * time.Hour

	sessionIDBytes = 32
)

// SessionStore keeps server-side sessions in memory with an expiry time.
type SessionStore struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	ttl      time.Duration
	now      func() time.Time
}

// NewSessionStore creates an in-memory session store. A non-positive ttl
// falls back to SessionTTL.
func NewSessionStore(ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = SessionTTL
	}
	return &SessionStore{
		sessions: make(map[string]time.Time),
		ttl:      ttl,
		now:      time.Now,
	}
}

// TTL returns the configured session lifetime.
func (s *SessionStore) TTL() time.Duration {
	return s.ttl
}

// Create generates a new random session id and stores it with an expiry.
func (s *SessionStore) Create() (string, time.Time, error) {
	raw := make([]byte, sessionIDBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, fmt.Errorf("generate session id: %w", err)
	}
	id := hex.EncodeToString(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupLocked(now)
	expires := now.Add(s.ttl)
	s.sessions[id] = expires
	return id, expires, nil
}

// Valid reports whether id refers to a live, unexpired session.
func (s *SessionStore) Valid(id string) bool {
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	expires, ok := s.sessions[id]
	if !ok {
		return false
	}
	if !now.Before(expires) {
		delete(s.sessions, id)
		return false
	}
	return true
}

// Delete removes a session id.
func (s *SessionStore) Delete(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
}

func (s *SessionStore) cleanupLocked(now time.Time) {
	for id, expires := range s.sessions {
		if !now.Before(expires) {
			delete(s.sessions, id)
		}
	}
}
