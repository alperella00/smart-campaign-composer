// Package worker, kuyruğu provider'a bağlayan döngüdür: mesajı alır, sırasını bekler,
// gönderir ve sonucunu yazar.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/provider"
	"smart-campaign-composer/internal/queue"
)

const (
	// queryTimeout, tek bir veritabanı işinin en uzun süresidir.
	queryTimeout = 5 * time.Second
	// resultTimeout, sonucu yazma denemelerinin toplam süresidir. En uzun kapanış 5 (son
	// kontrol) + 1 (sıra) + 10 (HTTP) + 10 = 26 saniyedir; compose.yml'deki
	// stop_grace_period bundan uzun olmalıdır.
	resultTimeout = 10 * time.Second
)

// Channels, birbirini bekletmeyen kanallardır; her birinin goroutine'leri ayrıdır.
var Channels = []string{"sms", "email"}

// resultRetry, yazılamayan sonucun tekrar aralığıdır.
var resultRetry = backoff.Policy{Base: 200 * time.Millisecond, Max: 2 * time.Second}

// Sender, provider'a istek atan parçadır (provider.Client).
type Sender interface {
	Send(ctx context.Context, m provider.Message) provider.Result
}

type Worker struct {
	DB         *pgxpool.Pool
	Sender     Sender
	Name       string         // deneme satırına yazılır
	PerChannel int            // kanal başına goroutine, yani aynı anda işlenen mesaj
	Idle       time.Duration  // kuyruk boşken bekleme
	Retry      backoff.Policy // gönderilemeyen mesajın aralığı
	Outage     backoff.Policy // veritabanı hatasından sonraki aralık
}

// Run, ctx iptal edilene kadar çalışır ve eldeki mesajlar bitmeden dönmez: yoldaki isteğin
// sonucu yazılır, gönderilmemiş mesaj kuyruğa döner.
func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, channel := range Channels {
		for range w.PerChannel {
			wg.Go(func() { w.loop(ctx, channel) })
		}
	}
	wg.Wait()
}

// loop tek goroutine'in işidir: bir mesaj al, bitir, yenisini al.
func (w *Worker) loop(ctx context.Context, channel string) {
	failures := 0
	for ctx.Err() == nil {
		found, err := w.next(ctx, channel)
		var wait time.Duration
		switch {
		case err != nil:
			wait = w.Outage.Delay(failures)
			failures++
			slog.Error("mesaj işlenemedi", "kanal", channel, "bekleme", wait.String(), "hata", err)
		case !found:
			failures, wait = 0, w.Idle
		default:
			failures = 0
		}
		if backoff.Sleep(ctx, wait) != nil {
			return
		}
	}
}

// next sıradaki mesajı alıp işler; mesaj yoksa false döner. Beklenmedik hata (panic) yalnızca
// bu mesajı etkiler: sahipliği dolunca yeniden alınır, 15 dakikası dolunca biter.
func (w *Worker) next(ctx context.Context, channel string) (found bool, err error) {
	var m queue.Message
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("mesaj %d: beklenmedik hata: %v\n%s", m.ID, r, debug.Stack())
		}
	}()
	// Kapanış sinyali almayı yarıda kesmez; kesseydi alındığını bilmediğimiz mesaj 30 saniye
	// sahipsiz beklerdi.
	err = query(context.WithoutCancel(ctx), func(ctx context.Context) error {
		m, found, err = queue.Claim(ctx, w.DB, channel)
		return err
	})
	if err != nil || !found {
		return false, err
	}
	return true, w.process(ctx, m)
}

func (w *Worker) process(ctx context.Context, m queue.Message) error {
	// steady kapanış sinyaliyle kesilmez. Kapanışı yalnızca sırasını bekleyen mesaj duyar.
	steady := context.WithoutCancel(ctx)
	if m.Expired {
		return w.end(steady, m, queue.Expired)
	}
	verdict, err := queue.Begin(ctx, w.DB, m, w.Name)
	switch {
	case err != nil && ctx.Err() != nil: // kapanıyoruz, istek atılmadı
		return w.release(steady, m)
	case err != nil:
		return errors.Join(err, w.release(steady, m))
	case verdict == queue.Paused:
		return w.release(steady, m)
	case verdict == queue.NoConsent:
		return w.end(steady, m, queue.ConsentWithdrawn)
	case verdict == queue.TooOld:
		return w.end(steady, m, queue.Expired)
	case verdict != queue.Send: // Lost: mesaj artık başkasının
		return nil
	}

	result := w.Sender.Send(steady, provider.Message{
		Key: strconv.FormatInt(m.ID, 10), Channel: m.Channel, To: m.Recipient, Subject: m.Subject, Body: m.Body,
	})
	return w.finish(steady, m, result)
}

// finish sonucu yazar, yazamazsa kısa aralıklarla yeniden dener. Hiç yazamazsa deneme
// "sonucu bilinmiyor" kalır; mesaj sahipliği dolunca aynı anahtarla yeniden gönderilir.
func (w *Worker) finish(ctx context.Context, m queue.Message, result provider.Result) error {
	ctx, cancel := context.WithTimeout(ctx, resultTimeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		err := query(ctx, func(ctx context.Context) error {
			return queue.Finish(ctx, w.DB, m, result, w.Retry)
		})
		if err == nil {
			return nil
		}
		if backoff.Sleep(ctx, resultRetry.Delay(attempt)) != nil {
			return fmt.Errorf("mesaj %d: sonuç yazılamadı: %w", m.ID, err)
		}
	}
}

func (w *Worker) end(ctx context.Context, m queue.Message, reason queue.Reason) error {
	return query(ctx, func(ctx context.Context) error { return queue.End(ctx, w.DB, m, reason) })
}

func (w *Worker) release(ctx context.Context, m queue.Message) error {
	return query(ctx, func(ctx context.Context) error { return queue.Release(ctx, w.DB, m) })
}

// query, donmuş bir bağlantıda takılmamak için her veritabanı işine süre koyar.
func query(ctx context.Context, work func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return work(ctx)
}
