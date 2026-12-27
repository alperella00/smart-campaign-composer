// Package backoff, artan aralıkla yeniden denemeyi tek yerde tutar.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

// Policy bekleme süresinin nereden başlayıp nerede sabitleneceğini söyler.
type Policy struct {
	Base time.Duration
	Max  time.Duration
}

// Database, veritabanına ulaşılamadığında kullanılan aralıktır: 1, 2, 4 ... 30 sn.
var Database = Policy{Base: time.Second, Max: 30 * time.Second}

// Message, gönderilemeyen mesajın tekrar aralığıdır: 1, 2, 4 ... 30 sn.
var Message = Policy{Base: time.Second, Max: 30 * time.Second}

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

// WithJitter, beklemeye en fazla yarısı kadar rastgele pay ekler. Aynı anda hata alan
// mesajlar böylece aynı anda geri gelmez.
func (p Policy) WithJitter(attempt int) time.Duration {
	delay := p.Delay(attempt)
	return delay + rand.N(delay/2+1)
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
