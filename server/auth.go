package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const adminCookie = "signage_admin"

type loginSessions struct {
	mu       sync.Mutex
	sessions map[[32]byte]session
	attempts []time.Time
}

type session struct {
	userID  int64
	version int64
	expires time.Time
}

func newLoginSessions() *loginSessions {
	return &loginSessions{sessions: make(map[[32]byte]session)}
}

type permission int

const (
	readPrograms permission = iota
	editPrograms
	publishPrograms
	readDevices
	manageDevices
	manageUsers
)

func allowed(role string, action permission) bool {
	switch role {
	case "admin":
		return true
	case "editor":
		return action == readPrograms || action == editPrograms
	case "publisher":
		return action == readPrograms || action == publishPrograms || action == readDevices
	default:
		return false
	}
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}
	u, err := url.Parse(origin)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return err == nil && strings.EqualFold(u.Host, r.Host) && u.Scheme == scheme
}

func (a *loginSessions) issue(w http.ResponseWriter, r *http.Request, userID, version int64) bool {
	raw := make([]byte, 32)
	rand.Read(raw)
	value := hex.EncodeToString(raw)
	now := time.Now()
	a.mu.Lock()
	for token, entry := range a.sessions {
		if !entry.expires.After(now) {
			delete(a.sessions, token)
		}
	}
	if len(a.sessions) >= 256 {
		a.mu.Unlock()
		return false
	}
	if key, ok := sessionKey(r); ok {
		delete(a.sessions, key)
	}
	a.sessions[sha256.Sum256([]byte(value))] = session{userID: userID, version: version, expires: now.Add(12 * time.Hour)}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: value, Path: "/api/v1/", HttpOnly: true,
		Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	return true
}

func sessionKey(r *http.Request) ([32]byte, bool) {
	c, err := r.Cookie(adminCookie)
	if err != nil || len(c.Value) != 64 {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(c.Value)), true
}

func (s service) sessionAccount(r *http.Request) (userAccount, error) {
	var user userAccount
	if s.logins == nil {
		return user, sql.ErrNoRows
	}
	key, ok := sessionKey(r)
	if !ok {
		return user, sql.ErrNoRows
	}
	a := s.logins
	a.mu.Lock()
	entry := a.sessions[key]
	if !entry.expires.After(time.Now()) {
		delete(a.sessions, key)
		a.mu.Unlock()
		return user, sql.ErrNoRows
	}
	a.mu.Unlock()
	err := s.db.QueryRowContext(r.Context(), `
 SELECT id,username,role,enabled FROM users WHERE id=? AND enabled=1 AND session_version=?`,
		entry.userID, entry.version).Scan(&user.ID, &user.Username, &user.Role, &user.Enabled)
	if errors.Is(err, sql.ErrNoRows) {
		a.mu.Lock()
		delete(a.sessions, key)
		a.mu.Unlock()
	}
	return user, err
}

func (s service) requirePermission(w http.ResponseWriter, r *http.Request, action permission) bool {
	_, ok := s.authorizedAccount(w, r, action)
	return ok
}

func (s service) authorizedAccount(w http.ResponseWriter, r *http.Request, action permission) (userAccount, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" && r.Method != "HEAD" && !sameOrigin(r) {
		http.Error(w, "invalid origin", 403)
		return userAccount{}, false
	}
	user, err := s.sessionAccount(r)
	if !writeSessionError(w, err) {
		return userAccount{}, false
	}
	if !allowed(user.Role, action) {
		http.Error(w, "此账号没有该操作权限", 403)
		return userAccount{}, false
	}
	return user, true
}

func writeSessionError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "unauthorized", 401)
		return false
	}
	if err != nil {
		http.Error(w, "无法验证会话", 503)
		return false
	}
	return true
}

func (s service) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.logins == nil {
		http.Error(w, "password login unavailable", 503)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "invalid origin", 403)
		return
	}
	var input struct{ Username, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil ||
		!validPassword(input.Password) || len(input.Username) > 256 {
		http.Error(w, "invalid credentials", 401)
		return
	}
	a := s.logins
	a.mu.Lock()
	cutoff := time.Now().Add(-time.Minute)
	kept := a.attempts[:0]
	for _, at := range a.attempts {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	a.attempts = kept
	if len(a.attempts) >= 8 {
		a.mu.Unlock()
		http.Error(w, "try again later", 429)
		return
	}
	a.attempts = append(a.attempts, time.Now())
	a.mu.Unlock()
	name, valid := normalizeUsername(input.Username)
	if !valid {
		http.Error(w, "invalid credentials", 401)
		return
	}
	var user userAccount
	var salt, expected []byte
	var version int64
	err := s.db.QueryRowContext(r.Context(), `
	SELECT id,username,role,enabled,salt,password_hash,session_version FROM users WHERE username=?`, name).
		Scan(&user.ID, &user.Username, &user.Role, &user.Enabled, &salt, &expected, &version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "password login unavailable", 503)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		salt = make([]byte, 16)
		expected = make([]byte, 32)
	}
	derived, err := passwordHash(input.Password, salt)
	if err != nil || subtle.ConstantTimeCompare(derived, expected) != 1 || !user.Enabled {
		http.Error(w, "invalid credentials", 401)
		return
	}
	if !a.issue(w, r, user.ID, version) {
		http.Error(w, "session limit reached", 503)
		return
	}
	respond(w, 200, user)
}

func (s service) currentSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, err := s.sessionAccount(r)
	if writeSessionError(w, err) {
		respond(w, 200, user)
	}
}

func (s service) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "invalid origin", 403)
		return
	}
	if key, ok := sessionKey(r); ok && s.logins != nil {
		s.logins.mu.Lock()
		delete(s.logins.sessions, key)
		s.logins.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Path: "/api/v1/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
	w.WriteHeader(204)
}
