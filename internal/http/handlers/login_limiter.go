package handlers

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxLoginFailures = 5
	defaultLoginWindow      = 5 * time.Minute
	defaultLoginBaseBlock   = 1 * time.Minute
	defaultLoginMaxBlock    = 15 * time.Minute
	maxTrackedLoginIPs      = 4096
)

type loginAttemptState struct {
	failures     int
	strikes      int
	lastFailure  time.Time
	blockedUntil time.Time
}

// LoginRateLimiter tracks per-IP failed login attempts and applies exponential
// cooldown blocks after repeated failures.
type LoginRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]*loginAttemptState
	maxFailures int
	window      time.Duration
	baseBlock   time.Duration
	maxBlock    time.Duration
	now         func() time.Time
}

// NewLoginRateLimiter creates a rate limiter with default brute-force thresholds.
func NewLoginRateLimiter() *LoginRateLimiter {
	return &LoginRateLimiter{
		entries:     make(map[string]*loginAttemptState),
		maxFailures: defaultMaxLoginFailures,
		window:      defaultLoginWindow,
		baseBlock:   defaultLoginBaseBlock,
		maxBlock:    defaultLoginMaxBlock,
		now:         time.Now,
	}
}

// Allow checks whether an IP is currently permitted to attempt login.
func (l *LoginRateLimiter) Allow(ip string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}

	now := l.nowTime()
	l.mu.Lock()
	defer l.mu.Unlock()

	state, ok := l.entries[ip]
	if !ok {
		return true, 0
	}
	if !state.blockedUntil.IsZero() && now.Before(state.blockedUntil) {
		return false, state.blockedUntil.Sub(now)
	}
	return true, 0
}

// RecordFailure records a failed login attempt for ip and returns any newly
// activated block duration.
func (l *LoginRateLimiter) RecordFailure(ip string) time.Duration {
	if l == nil {
		return 0
	}

	now := l.nowTime()
	l.mu.Lock()
	defer l.mu.Unlock()

	state, ok := l.entries[ip]
	if !ok {
		if len(l.entries) >= maxTrackedLoginIPs {
			l.pruneLocked(now)
		}
		state = &loginAttemptState{}
		l.entries[ip] = state
	} else {
		blockExpired := state.blockedUntil.IsZero() || !now.Before(state.blockedUntil)
		if blockExpired {
			if !state.blockedUntil.IsZero() && now.Sub(state.blockedUntil) >= l.window {
				state.failures = 0
				state.strikes = 0
				state.blockedUntil = time.Time{}
			} else if !state.lastFailure.IsZero() && now.Sub(state.lastFailure) >= l.window {
				state.failures = 0
				state.strikes = 0
				state.blockedUntil = time.Time{}
			}
		}
	}

	state.failures++
	state.lastFailure = now
	if state.failures < l.maxFailures {
		return 0
	}

	block := l.baseBlock
	for i := 0; i < state.strikes; i++ {
		if block >= l.maxBlock {
			block = l.maxBlock
			break
		}
		block *= 2
	}
	if block > l.maxBlock {
		block = l.maxBlock
	}

	state.strikes++
	state.failures = 0
	state.blockedUntil = now.Add(block)
	return block
}

// RecordSuccess clears any recorded login failures for ip.
func (l *LoginRateLimiter) RecordSuccess(ip string) {
	if l == nil {
		return
	}

	l.mu.Lock()
	delete(l.entries, ip)
	l.mu.Unlock()
}

func (l *LoginRateLimiter) nowTime() time.Time {
	if l != nil && l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *LoginRateLimiter) pruneLocked(now time.Time) {
	for ip, state := range l.entries {
		blockExpired := state.blockedUntil.IsZero() || !now.Before(state.blockedUntil)
		if blockExpired && now.Sub(state.lastFailure) >= l.window {
			delete(l.entries, ip)
		}
	}
	if len(l.entries) < maxTrackedLoginIPs {
		return
	}

	var oldestIP string
	var oldestTime time.Time
	first := true
	for ip, state := range l.entries {
		if first || state.lastFailure.Before(oldestTime) {
			oldestIP = ip
			oldestTime = state.lastFailure
			first = false
		}
	}
	if oldestIP != "" || first {
		delete(l.entries, oldestIP)
	}
}

func clientIPFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	addr := strings.TrimSpace(r.RemoteAddr)
	if addr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return strings.TrimSpace(host)
	}
	return addr
}
