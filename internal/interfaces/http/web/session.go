package web

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"sync"
	"time"
)

// Storage keeps serialized sessions. It is the port the session store needs;
// the infrastructure layer supplies the implementation.
type Storage interface {
	Get(key string) ([]byte, error) // nil, nil for a missing or expired key
	Set(key string, val []byte, exp time.Duration) error
	Delete(key string) error
}

// SessionConfig configures a SessionStore.
type SessionConfig struct {
	Storage    Storage
	Expiration time.Duration
	// CookieName defaults to "session_id".
	CookieName     string
	CookieSecure   bool
	CookieHTTPOnly bool
	CookieSameSite string
}

// SessionStore reads and writes sessions identified by a cookie.
type SessionStore struct{ cfg SessionConfig }

// NewSessionStore returns a store; with no Storage the sessions live in memory.
func NewSessionStore(cfg SessionConfig) *SessionStore {
	if cfg.Storage == nil {
		cfg.Storage = &memoryStorage{items: map[string]memoryItem{}}
	}
	if cfg.CookieName == "" {
		cfg.CookieName = "session_id"
	}
	if cfg.Expiration <= 0 {
		cfg.Expiration = 24 * time.Hour
	}
	return &SessionStore{cfg: cfg}
}

type sessionKey struct{}

// Session is one visitor's data. Changes reach the storage and the browser on Save.
type Session struct {
	store *SessionStore
	c     *Ctx
	id    string
	data  map[string]any
	fresh bool
}

// Get returns the request's session, a new empty one when there is none. It is
// read once per request.
func (s *SessionStore) Get(c *Ctx) (*Session, error) {
	if sess, ok := c.Locals(sessionKey{}).(*Session); ok {
		return sess, nil
	}
	sess := &Session{store: s, c: c, data: map[string]any{}}
	if id := c.Cookies(s.cfg.CookieName); id != "" {
		raw, err := s.cfg.Storage.Get(id)
		if err != nil {
			return nil, err
		}
		if raw != nil {
			var data map[string]any
			if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&data); err == nil && data != nil {
				sess.id, sess.data = id, data
			}
		}
	}
	if sess.id == "" {
		sess.id, sess.fresh = newSessionID(), true
	}
	c.Locals(sessionKey{}, sess)
	return sess, nil
}

func newSessionID() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ID is the session's identifier.
func (s *Session) ID() string { return s.id }

// Get is a stored value, nil when absent.
func (s *Session) Get(key string) any { return s.data[key] }

// Set stores a value; Save makes it last.
func (s *Session) Set(key string, val any) { s.data[key] = val }

// Delete removes a value.
func (s *Session) Delete(key string) { delete(s.data, key) }

// Save writes the session and sets its cookie.
func (s *Session) Save() error {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(&s.data); err != nil {
		return err
	}
	if err := s.store.cfg.Storage.Set(s.id, buf.Bytes(), s.store.cfg.Expiration); err != nil {
		return err
	}
	s.fresh = false
	s.c.Cookie(&Cookie{
		Name: s.store.cfg.CookieName, Value: s.id, Path: "/",
		MaxAge: int(s.store.cfg.Expiration / time.Second), Expires: time.Now().Add(s.store.cfg.Expiration),
		Secure: s.store.cfg.CookieSecure, HTTPOnly: s.store.cfg.CookieHTTPOnly, SameSite: s.store.cfg.CookieSameSite,
	})
	return nil
}

// Regenerate gives the session a new identifier, keeping its data, and drops
// the old one. Do it on login, so an identifier set before it is worthless.
func (s *Session) Regenerate() error {
	if !s.fresh {
		if err := s.store.cfg.Storage.Delete(s.id); err != nil {
			return err
		}
	}
	s.id, s.fresh = newSessionID(), true
	return nil
}

// Destroy ends the session and clears its cookie.
func (s *Session) Destroy() error {
	if !s.fresh {
		if err := s.store.cfg.Storage.Delete(s.id); err != nil {
			return err
		}
	}
	s.data = map[string]any{}
	s.fresh = true
	s.c.Cookie(&Cookie{
		Name: s.store.cfg.CookieName, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(0, 0),
		Secure: s.store.cfg.CookieSecure, HTTPOnly: s.store.cfg.CookieHTTPOnly, SameSite: s.store.cfg.CookieSameSite,
	})
	return nil
}

type memoryItem struct {
	val []byte
	exp time.Time
}

type memoryStorage struct {
	mu    sync.Mutex
	items map[string]memoryItem
}

func (m *memoryStorage) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	if !ok || time.Now().After(it.exp) {
		delete(m.items, key)
		return nil, nil
	}
	return it.val, nil
}

func (m *memoryStorage) Set(key string, val []byte, exp time.Duration) error {
	if key == "" {
		return errors.New("empty session key")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[key] = memoryItem{val: val, exp: time.Now().Add(exp)}
	return nil
}

func (m *memoryStorage) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, key)
	return nil
}
