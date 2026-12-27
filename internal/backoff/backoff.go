// Package backoff, artan aralıkla yeniden denemeyi tek yerde tutar.
package backoff

import (
	"context"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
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

// RetryAfter başlığı beklemeye çevirir. Yoksa, bozuksa veya geçmişteyse 0 döner. Çok büyük
// değer kısaltılmaz, yalnızca Go'nun sayabildiği en uzun süreye (292 yıl) sabitlenir.
//
// HTTP tarihi provider'ın saatiyle yazılmıştır; farkı kendi saatimizle değil, aynı cevabın
// Date başlığıyla alırız. Yoksa saatimiz ileriyse erken istek atardık.
func RetryAfter(value, date string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || seconds > int64(math.MaxInt64/time.Second) {
			return math.MaxInt64
		}
		return time.Duration(seconds) * time.Second
	}
	until, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	if sent, err := http.ParseTime(date); err == nil {
		now = sent
	}
	return max(0, until.Sub(now)) // Sub taşmaz, sınırda kalır
}
