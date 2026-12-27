package mockprovider

import (
	"slices"
	"sync"
	"time"
)

const (
	limitPerWindow = 100
	limitWindow    = time.Second
)

// limiter, provider'ın kendi hız sınırıdır: kanal başına son 1 saniyede 100 istek.
// Bellektedir; bizim worker'ların ortak sınırıyla ilgisi yoktur, onu denetler.
type limiter struct {
	mu       sync.Mutex
	arrivals map[string][]time.Time
}

// allow isteği sayar ve sınırın içinde mi söyler. Reddedilen istek de sayılır.
func (l *limiter) allow(channel string, at time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := slices.DeleteFunc(l.arrivals[channel], func(t time.Time) bool {
		return at.Sub(t) >= limitWindow
	})
	l.arrivals[channel] = append(recent, at)
	return len(recent) < limitPerWindow
}
