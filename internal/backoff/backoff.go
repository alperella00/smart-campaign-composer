// Package backoff, artan aralıkla yeniden denemeyi tek yerde tutar.
package backoff

import (
	"context"
	"time"
)

// Policy bekleme süresinin nereden başlayıp nerede sabitleneceğini söyler.
type Policy struct {
	Base time.Duration
	Max  time.Duration
}

// Database, veritabanına ulaşılamadığında kullanılan aralıktır: 1, 2, 4 ... 30 sn.
var Database = Policy{Base: time.Second, Max: 30 * time.Second}

// Delay, attempt numaralı (0'dan başlar) başarısız denemeden sonraki beklemedir.
func (p Policy) Delay(attempt int) time.Duration {
	delay := p.Base
	for range attempt {
		if delay >= p.Max/2 {
			return p.Max
		}
		delay *= 2
	}
	return min(delay, p.Max)
}

// Sleep süre dolana ya da ctx iptal edilene kadar bekler.
func Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
