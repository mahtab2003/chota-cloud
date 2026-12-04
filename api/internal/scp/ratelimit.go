package scp

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// ---------- Phase 8 hardening: in-memory rate limiting ----------
// A simple sliding-window limiter over auth and claim endpoints —
// the endpoints where credential stuffing and claim farming pay.
// It is deliberately small and in-process: keys are client IPs
// (auth, and the unauthenticated link-completion callback) or
// account ids (authenticated claim endpoints). Documented limits:
// a single process keeps its own buckets, so behind multiple API
// replicas the effective limit multiplies by the replica count, and
// behind a reverse proxy all users share the proxy's IP bucket for
// auth — production should ALSO rate-limit at the edge (see the
// README production checklist). Within those limits it is a real
// brake: argon2id logins are expensive by design, and 30 attempts a
// minute per IP is far below any human pace and far above the test
// suite's.

const (
	defaultAuthRateLimit  = 30 // attempts per minute per IP (register + login)
	defaultClaimRateLimit = 60 // claim calls per minute per account (or IP for callbacks)
	rateWindow            = time.Minute
)

type rateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newRateLimiter() *rateLimiter { return &rateLimiter{hits: map[string][]time.Time{}} }

// allow records one hit for key and reports whether it is within
// limit for the trailing window.
func (l *rateLimiter) allow(key string, limit int, window time.Duration, now time.Time) bool {
	if limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeTooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeJSON(w, http.StatusTooManyRequests, map[string]string{
		"error": "rate limit exceeded — slow down and retry shortly",
	})
}

// limitByIP wraps a plain handler with a per-IP bucket.
func (s *Server) limitByIP(bucket string, limit func() int, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.rl.allow(bucket+":ip:"+clientIP(r), limit(), rateWindow, time.Now()) {
			writeTooMany(w)
			return
		}
		next(w, r)
	}
}

// limitByAccount wraps an authenticated handler with a per-account
// bucket (applied inside s.auth, so the account is known).
func (s *Server) limitByAccount(bucket string, limit func() int, next handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, a *Account) {
		if !s.rl.allow(bucket+":acct:"+a.ID, limit(), rateWindow, time.Now()) {
			writeTooMany(w)
			return
		}
		next(w, r, a)
	}
}
