package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const sessionCookie = "__Host-viewer06_session"
const sessionLifetime = 8 * time.Hour
const sessionIdle = 30 * time.Minute

type session struct {
	csrf              string
	expires, timeSeen time.Time
	sockets           map[*websocket.Conn]struct{}
}
type rateEntry struct {
	failures   int
	last, next time.Time
}
type authManager struct {
	mu        sync.Mutex
	sessions  map[[32]byte]*session
	attempts  map[string]rateEntry
	hash      passwordHash
	verifying chan struct{}
	now       func() time.Time
}

func newAuth(h passwordHash) *authManager {
	return &authManager{sessions: map[[32]byte]*session{}, attempts: map[string]rateEntry{}, hash: h, verifying: make(chan struct{}, 1), now: time.Now}
}
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	return host
}
func sameOrigin(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Scheme == "https" && u.Host == r.Host && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Path == "" || u.Path == "/")
}
func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, message string) {
	sendJSON(w, status, map[string]string{"error": message})
}
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		problem(w, 415, "Envie dados JSON.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		problem(w, 400, "Dados invalidos.")
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		problem(w, 400, "Dados invalidos.")
		return false
	}
	return true
}
func (a *authManager) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	if !sameOrigin(r) {
		problem(w, 403, "Origem recusada.")
		return
	}
	ip, now := remoteIP(r), a.now()
	a.mu.Lock()
	if len(a.attempts) > 1024 {
		for key, value := range a.attempts {
			if now.Sub(value.last) > 15*time.Minute {
				delete(a.attempts, key)
			}
		}
	}
	entry := a.attempts[ip]
	denied := now.Before(entry.next) || len(a.attempts) > 2048
	a.mu.Unlock()
	if denied {
		w.Header().Set("Retry-After", "5")
		problem(w, 429, "Aguarde alguns segundos antes de tentar novamente.")
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if len(input.Password) > 1024 {
		problem(w, 400, "Dados invalidos.")
		return
	}
	select {
	case a.verifying <- struct{}{}:
		defer func() { <-a.verifying }()
	default:
		w.Header().Set("Retry-After", "2")
		problem(w, 429, "Aguarde alguns segundos.")
		return
	}
	ok := a.hash.verify(input.Password)
	input.Password = ""
	a.mu.Lock()
	if !ok {
		entry.failures++
		delay := time.Duration(entry.failures*entry.failures) * time.Second
		if delay > time.Minute {
			delay = time.Minute
		}
		entry.last = now
		entry.next = now.Add(delay)
		a.attempts[ip] = entry
		a.mu.Unlock()
		problem(w, 401, "Senha incorreta.")
		return
	}
	delete(a.attempts, ip)
	if len(a.sessions) >= 256 {
		a.mu.Unlock()
		problem(w, 503, "Limite de sessoes atingido.")
		return
	}
	token, csrf := randomToken(), randomToken()
	key := sha256.Sum256([]byte(token))
	a.sessions[key] = &session{csrf: csrf, expires: now.Add(sessionLifetime), timeSeen: now, sockets: map[*websocket.Conn]struct{}{}}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds())})
	sendJSON(w, 200, map[string]any{"authenticated": true, "csrf": csrf, "version": version})
}
func (a *authManager) lookup(r *http.Request) ([32]byte, *session) {
	var empty [32]byte
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) > 128 {
		return empty, nil
	}
	key := sha256.Sum256([]byte(c.Value))
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[key]
	if s == nil {
		return empty, nil
	}
	if now.After(s.expires) || now.Sub(s.timeSeen) > sessionIdle {
		for ws := range s.sockets {
			_ = ws.Close()
		}
		delete(a.sessions, key)
		return empty, nil
	}
	s.timeSeen = now
	return key, s
}
func (a *authManager) require(w http.ResponseWriter, r *http.Request) ([32]byte, *session) {
	key, s := a.lookup(r)
	if s == nil {
		problem(w, 401, "Entre para continuar.")
	}
	return key, s
}
func (a *authManager) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	_, s := a.require(w, r)
	if s != nil {
		sendJSON(w, 200, map[string]any{"authenticated": true, "csrf": s.csrf, "expires": s.expires, "version": version})
	}
}
func (a *authManager) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	key, s := a.require(w, r)
	if s == nil {
		return
	}
	if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf)) != 1 {
		problem(w, 403, "Solicitacao recusada.")
		return
	}
	a.mu.Lock()
	if current := a.sessions[key]; current != nil {
		for ws := range current.sockets {
			_ = ws.Close()
		}
		delete(a.sessions, key)
	}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	sendJSON(w, 200, map[string]bool{"authenticated": false})
}
func (a *authManager) attach(key [32]byte, ws *websocket.Conn) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[key]
	if s == nil {
		return false
	}
	s.sockets[ws] = struct{}{}
	return true
}
func (a *authManager) detach(key [32]byte, ws *websocket.Conn) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[key]; s != nil {
		delete(s.sockets, ws)
	}
}
func (a *authManager) sweep() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for key, s := range a.sessions {
		if now.After(s.expires) || now.Sub(s.timeSeen) > sessionIdle {
			for ws := range s.sockets {
				_ = ws.Close()
			}
			delete(a.sessions, key)
		}
	}
	for key, e := range a.attempts {
		if now.Sub(e.last) > 15*time.Minute {
			delete(a.attempts, key)
		}
	}
}
func (a *authManager) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sessions {
		for ws := range s.sockets {
			_ = ws.Close()
		}
	}
	clear(a.sessions)
}
