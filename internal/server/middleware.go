package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/webui"
)

// withRequest sets up the request's state, learns the client's address,
// recovers from panics and logs the request.
func (s *Server) withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		st := &reqState{ip: s.clientIP(r)}
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, st))
		rec := &recorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				if rec.status == 0 {
					s.problem(rec, http.StatusInternalServerError, "internal", "Something went wrong", "")
				}
			}
			s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", s.now().Sub(start).Milliseconds(), "ip", st.ip.String())
		}()
		next.ServeHTTP(rec, r)
	})
}

// recorder notes the status a handler answered with.
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach Flush on the real writer.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// clientIP is the address the request came from: the connection's, unless
// that's a trusted proxy, in which case the nearest address in
// X-Forwarded-For that isn't one.
func (s *Server) clientIP(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := ap.Addr().Unmap()
	if !s.trusted(ip) {
		return ip
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		ip = hop.Unmap()
		if !s.trusted(ip) {
			break
		}
	}
	return ip
}

func (s *Server) trusted(ip netip.Addr) bool {
	for _, p := range s.cfg.Proxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", webui.CSP("")) // pages set their own, with a nonce
		}
		next.ServeHTTP(w, r)
	})
}

// Sessions.

const (
	sessionTTL = 30 * 24 * time.Hour
	// A session's expiry moves forward at most this often, so that
	// reading doesn't write on every request.
	touchEvery = 12 * time.Hour
)

// cookieName: the __Host- prefix makes browsers insist on Secure, Path=/
// and no Domain, so a sibling subdomain can't plant one. It needs HTTPS.
func (s *Server) cookieName() string {
	if s.cfg.Secure() {
		return "__Host-twtxter"
	}
	return "twtxter"
}

func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token, ok := bearer(r); ok {
			s.withApp(next, token, w, r)
			return
		}
		c, err := r.Cookie(s.cookieName())
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		hash := auth.HashToken(c.Value)
		u, sess, err := s.st.SessionUser(r.Context(), hash)
		switch {
		case errors.Is(err, store.ErrNotFound):
			s.clearCookie(w)
		case err != nil:
			s.fail(w, r, err)
			return
		default:
			st := state(r)
			st.user, st.tokenHash = &u, hash
			if s.now().Sub(sess.SeenAt) > touchEvery {
				exp := s.now().Add(sessionTTL)
				if err := s.st.TouchSession(r.Context(), hash, exp); err == nil {
					s.setCookie(w, c.Value, exp)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// startSession signs u in on this browser, ending the session it had.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	st := state(r)
	if st.tokenHash != nil {
		_ = s.st.DeleteSession(r.Context(), st.tokenHash)
	}
	token, hash := auth.NewToken()
	exp := s.now().Add(sessionTTL)
	if err := s.st.CreateSession(r.Context(), hash, u.ID, exp, r.UserAgent(), st.ip.String()); err != nil {
		return err
	}
	st.user, st.tokenHash = &u, hash
	s.setCookie(w, token, exp)
	return nil
}

func (s *Server) setCookie(w http.ResponseWriter, token string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/", Expires: exp,
		HttpOnly: true, Secure: s.cfg.Secure(), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.Secure(), SameSite: http.SameSiteLaxMode,
	})
}

// Rate limits.

// limiter keeps a token bucket per client address. newLimiter's is for
// signing in, setting up, joining and changing passwords: 10 tries at
// once, then one every 3 seconds. Argon2 already makes each guess cost
// the pod 100 ms.
type limiter struct {
	mu      sync.Mutex
	buckets map[netip.Addr]*bucket
	last    time.Time
	every   time.Duration
	burst   int
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

func newLimiter() *limiter { return newLimiterEvery(3*time.Second, 10) }

func newLimiterEvery(every time.Duration, burst int) *limiter {
	return &limiter{buckets: map[netip.Addr]*bucket{}, every: every, burst: burst}
}

func (l *limiter) allow(ip netip.Addr, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.last) > 10*time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.seen) > 30*time.Minute {
				delete(l.buckets, k)
			}
		}
		l.last = now
	}
	b := l.buckets[ip]
	if b == nil {
		b = &bucket{lim: rate.NewLimiter(rate.Every(l.every), l.burst)}
		l.buckets[ip] = b
	}
	b.seen = now
	res := b.lim.ReserveN(now, 1)
	if d := res.DelayFrom(now); d > 0 {
		res.CancelAt(now)
		return false, d
	}
	return true, 0
}

func (s *Server) limited(h http.HandlerFunc) http.HandlerFunc {
	return s.limitedBy(func() *limiter { return s.limits }, h)
}

// limitedBy answers 429 past the limiter's limit. It asks for the limiter
// on each request, so that tests can start one afresh.
func (s *Server) limitedBy(l func() *limiter, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := l().allow(state(r).ip, s.now()); !ok {
			secs := int(wait/time.Second) + 1
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			s.problem(w, http.StatusTooManyRequests, "rate_limited", "Too many tries",
				fmt.Sprintf("Too many tries. Wait %d seconds, then try again.", secs))
			return
		}
		h(w, r)
	}
}
