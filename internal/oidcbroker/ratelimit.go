package oidcbroker

import (
	"crypto/sha256"
	"sync"
	"time"
)

const (
	rejectionCredentialInterval = 30 * time.Second
	rejectionProjectInterval    = 5 * time.Second
	maxRejectionTrackers        = 10000
)

// rejectionLimiter bounds forced refreshes without retaining raw pod
// credentials. The project limit coalesces legitimate simultaneous 401s; the
// per-credential limit prevents one compromised pod from rotating continuously.
type rejectionLimiter struct {
	mu          sync.Mutex
	now         func() time.Time
	credentials map[[32]byte]time.Time
	projects    map[string]time.Time
	calls       uint64
}

func newRejectionLimiter() *rejectionLimiter {
	return &rejectionLimiter{
		now:         time.Now,
		credentials: map[[32]byte]time.Time{},
		projects:    map[string]time.Time{},
	}
}

// Allow reports whether a rejection request may trigger a provider refresh.
// Only a hash of the pod credential is retained.
func (l *rejectionLimiter) Allow(credential, project string) bool {
	if credential == "" || project == "" {
		return false
	}
	key := sha256.Sum256([]byte(credential))
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.calls%100 == 0 {
		l.pruneLocked(now)
	}
	if last, ok := l.credentials[key]; ok && now.Before(last.Add(rejectionCredentialInterval)) {
		return false
	}
	if last, ok := l.projects[project]; ok && now.Before(last.Add(rejectionProjectInterval)) {
		return false
	}
	if _, ok := l.credentials[key]; !ok && len(l.credentials) >= maxRejectionTrackers {
		return false
	}
	if _, ok := l.projects[project]; !ok && len(l.projects) >= maxRejectionTrackers {
		return false
	}
	l.credentials[key] = now
	l.projects[project] = now
	return true
}

func (l *rejectionLimiter) pruneLocked(now time.Time) {
	for key, last := range l.credentials {
		if !now.Before(last.Add(rejectionCredentialInterval)) {
			delete(l.credentials, key)
		}
	}
	for project, last := range l.projects {
		if !now.Before(last.Add(rejectionProjectInterval)) {
			delete(l.projects, project)
		}
	}
}
