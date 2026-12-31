// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/time/rate"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

const (
	cookieName = "sfdockl_session"
	csrfHeader = "X-CSRF-Token"
)

// Argon2id-Werte nach OWASP-Empfehlung, passend für eine NAS.
const (
	argonTime    = 2
	argonMemory  = 64 * 1024
	argonThreads = 1
	argonKeyLen  = 32
)

// HashPassword erzeugt einen Argon2id-Hash im üblichen PHC-Format.
func HashPassword(pw string) string {
	salt := randBytes(16)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, b.EncodeToString(salt), b.EncodeToString(key))
}

// CheckPassword prüft ein Passwort gegen einen Hash aus HashPassword.
func CheckPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var v int
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 1<<20 || t > 20 || p == 0 {
		return false
	}
	b := base64.RawStdEncoding
	salt, err1 := b.DecodeString(parts[4])
	want, err2 := b.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash gleicht die Rechenzeit bei unbekanntem Benutzer an.
var dummyHash = HashPassword("sfdockl-dummy")

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randToken(n int) string { return base64.RawURLEncoding.EncodeToString(randBytes(n)) }

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// principal ist der angemeldete Aufrufer.
type principal struct {
	user    *store.User
	session *store.Session
	key     *store.APIKey
}

func (p *principal) can(scope string) bool {
	if p == nil {
		return false
	}
	if p.user != nil {
		return true
	}
	if p.key == nil {
		return false
	}
	return p.key.Scope == store.ScopeControl || scope == store.ScopeUpload
}

type ctxKey struct{}

func who(r *http.Request) *principal {
	p, _ := r.Context().Value(ctxKey{}).(*principal)
	return p
}

// authenticate liest Sitzungs-Cookie oder API-Key. Nicht angemeldet = nil ohne Fehler,
// ein Fehler heißt: Die Datenbank antwortet gerade nicht.
func (s *Server) authenticate(r *http.Request) (*principal, error) {
	ctx := r.Context()
	if k := apiKeyFrom(r); k != "" {
		key, err := s.st.APIKeyByHash(ctx, sha(k))
		if err != nil {
			return nil, realErr(err)
		}
		return &principal{key: key}, nil
	}
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	days := s.m.Settings().Security.SessionDays
	se, err := s.st.SessionByHash(ctx, sha(c.Value), time.Duration(days)*24*time.Hour)
	if err != nil {
		return nil, realErr(err)
	}
	u, err := s.st.UserByID(ctx, se.UserID)
	if err != nil {
		return nil, realErr(err)
	}
	return &principal{user: u, session: se}, nil
}

// realErr lässt „gibt es nicht“ weg: Das ist keine Störung, sondern eine ungültige Anmeldung.
func realErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// busy meldet, dass die Anmeldung gerade nicht geprüft werden kann. Kein 401: Sonst fliegt man aus der Oberfläche.
func (s *Server) busy(w http.ResponseWriter, err error) {
	if !errors.Is(err, context.Canceled) { // sonst ist nur der Browser gegangen
		s.log.Warn("Database not answering", "err", err)
	}
	fail(w, http.StatusServiceUnavailable, "busy")
}

func apiKeyFrom(r *http.Request) string {
	if k := r.Header.Get("X-API-Key"); k != "" {
		return k
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	return ""
}

// require schützt einen Handler: angemeldet, passendes Recht, CSRF bei Sitzungen.
func (s *Server) require(scope string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.authenticate(r)
		if err != nil {
			s.busy(w, err)
			return
		}
		if p == nil {
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !p.can(scope) {
			fail(w, http.StatusForbidden, "forbidden_key")
			return
		}
		if p.session != nil && !safeMethod(r.Method) {
			got := r.Header.Get(csrfHeader)
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(p.session.CSRF)) != 1 {
				fail(w, http.StatusForbidden, "csrf")
				return
			}
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	}
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// startSession meldet einen Benutzer an und setzt das Cookie.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) (*store.Session, error) {
	sec := s.m.Settings().Security
	tok := randToken(32)
	now := time.Now()
	se := store.Session{
		TokenHash: sha(tok), UserID: u.ID, CSRF: randToken(24), Created: now, LastSeen: now,
		Expires: now.Add(time.Duration(sec.SessionDays) * 24 * time.Hour),
		Agent:   trimTo(r.UserAgent(), 200), IP: s.clientIP(r),
	}
	if err := s.st.CreateSession(r.Context(), se); err != nil {
		return nil, err
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: sec.SecureCookie || r.TLS != nil, MaxAge: sec.SessionDays * 86400,
	})
	return &se, nil
}

func clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}

func trimTo(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// clientIP liefert die Adresse des Aufrufers; hinter einem Reverse Proxy wahlweise aus X-Forwarded-For.
func (s *Server) clientIP(r *http.Request) string {
	if s.m.Settings().Security.TrustProxyHeader {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(ip) != nil {
				return ip
			}
		}
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(ip) != nil {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limiter begrenzt Anmeldeversuche pro Adresse.
type limiter struct {
	mu   sync.Mutex
	ips  map[string]*limEntry
	last time.Time
}

type limEntry struct {
	l    *rate.Limiter
	seen time.Time
}

func (l *limiter) allow(ip string, perMinute int) bool {
	if perMinute <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.ips == nil {
		l.ips = map[string]*limEntry{}
	}
	if now.Sub(l.last) > 10*time.Minute {
		for k, e := range l.ips {
			if now.Sub(e.seen) > 10*time.Minute {
				delete(l.ips, k)
			}
		}
		l.last = now
	}
	e := l.ips[ip]
	if e == nil {
		e = &limEntry{l: rate.NewLimiter(rate.Limit(float64(perMinute)/60), perMinute)}
		l.ips[ip] = e
	}
	e.seen = now
	return e.l.Allow()
}
