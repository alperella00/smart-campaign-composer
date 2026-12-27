package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
)

// lead, sırası geçen mesajın yeni sırasının ne kadar ileriden alınacağıdır: 50, 100, 200 ms ...
// En fazla 1 saniye, çünkü son kontrol istekten bu kadar önce yapılmış olabilir.
var lead = backoff.Policy{Base: 50 * time.Millisecond, Max: time.Second}

// queryTimeout, sıra alma ve son kontrol sorgularının her birinin en uzun süresidir.
const queryTimeout = 5 * time.Second

// Begin, mesaja hız sınırından sıra alır, sırasını bekler ve son kontrolü yapar. Send dönerse
// istek hemen atılmalıdır. Beklerken veritabanı bağlantısı tutulmaz.
//
// Veritabanı yavaşsa kontrol sıraya yetişemez. Aynı şekilde yeniden sıra almak yetmezdi, yine
// aynı kadar geç kalırdı. Bu yüzden her geç kalışta sıra biraz daha ileriden alınır ve kontrol
// o kadar erken başlar; istek yine sırasını bekler.
func Begin(ctx context.Context, db *pgxpool.Pool, m Message, worker string) (Verdict, error) {
	for late := 0; ; late++ {
		var ahead time.Duration
		if late > 0 {
			ahead = lead.Delay(late - 1)
		}
		slot, err := reserveOnce(ctx, db, m.Channel, ahead)
		if err != nil {
			return "", err
		}
		// Sıranın kendi saatimizdeki karşılığı. Cevap yolda geciktiyse gerçeğinden o kadar
		// sonradır, hiç önce değildir: istek erken çıkmaz.
		at := time.Now().Add(slot.Wait)
		if err := backoff.Sleep(ctx, time.Until(at)-ahead); err != nil {
			return "", err
		}
		v, err := startOnce(ctx, db, m, slot, worker)
		switch {
		case err != nil:
			return "", err
		case v == Send && time.Since(at) > maxLate:
			// Kontrol geçti ama cevabı geç geldi. Bu sırayla çıkmak hız sınırını bozardı.
			if err := cancelAttempt(ctx, db, m); err != nil {
				return "", err
			}
		case v == Send:
			// Deneme satırı açık: kapanış sinyali gelse de artık istek atılacak.
			return Send, backoff.Sleep(context.WithoutCancel(ctx), time.Until(at))
		case v != Late:
			return v, nil
		}
		slog.Warn("mesaj sırasını kaçırdı, yeni sıra alınacak", "mesaj", m.ID, "kaçıncı", late+1)
	}
}

func reserveOnce(ctx context.Context, db *pgxpool.Pool, channel string, ahead time.Duration) (Slot, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return Reserve(ctx, db, channel, ahead)
}

// startOnce, kapanış sinyaliyle yarıda kesilmez. Kesilseydi deneme satırının açılıp açılmadığı
// bilinmezdi ve hiç gitmemiş mesaj "belirsiz" görünürdü.
func startOnce(ctx context.Context, db *pgxpool.Pool, m Message, slot Slot, worker string) (Verdict, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	return Start(ctx, db, m, slot, worker)
}

// cancelAttempt, isteği hiç atılmamış denemenin satırını siler. Kapanış sinyaliyle kesilmez;
// satır kalsaydı hiç gitmemiş mesaj "belirsiz" görünürdü.
func cancelAttempt(ctx context.Context, db *pgxpool.Pool, m Message) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	_, err := db.Exec(ctx, "DELETE FROM message_attempts WHERE message_id = $1 AND claim_no = $2 AND outcome IS NULL",
		m.ID, m.ClaimNo)
	return err
}
