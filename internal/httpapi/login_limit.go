package httpapi

import (
	"maps"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	loginBurst    = 5
	loginInterval = time.Minute / loginBurst
)

type loginLimiter struct {
	mu        sync.Mutex
	clients   map[netip.Addr]*rate.Limiter
	nextSweep time.Time
}

func (l *loginLimiter) retryAfter(ip netip.Addr, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.nextSweep) {
		maps.DeleteFunc(l.clients, func(_ netip.Addr, bucket *rate.Limiter) bool {
			return bucket.TokensAt(now) >= loginBurst
		})
		l.nextSweep = now.Add(time.Minute)
	}
	bucket := l.clients[ip]
	if bucket == nil {
		bucket = rate.NewLimiter(rate.Every(loginInterval), loginBurst)
		l.clients[ip] = bucket
	}
	if bucket.AllowN(now, 1) {
		return 0
	}
	wait := time.Duration((1 - bucket.TokensAt(now)) * float64(loginInterval))
	return max(1, int((wait+time.Second-1)/time.Second))
}

func limitLogins(next http.Handler) http.Handler {
	limiter := loginLimiter{clients: make(map[netip.Addr]*rate.Limiter)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		ip := peer.Addr()
		if err != nil {
			ip, _ = netip.ParseAddr(r.RemoteAddr)
		}
		if seconds := limiter.retryAfter(ip.Unmap(), time.Now()); seconds > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many login attempts. Try again later.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
