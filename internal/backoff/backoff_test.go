package backoff

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDelayDoublesThenStaysAtMax(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30, 30}
	for attempt, seconds := range want {
		if got := Database.Delay(attempt); got != seconds*time.Second {
			t.Errorf("Delay(%d) = %v, beklenen %v", attempt, got, seconds*time.Second)
		}
	}
	if got := Database.Delay(1_000_000); got != 30*time.Second {
		t.Errorf("çok büyük denemede Delay = %v, beklenen 30s", got)
	}
}

func TestJitterAddsAtMostHalf(t *testing.T) {
	p := Policy{Base: time.Second, Max: 30 * time.Second}
	seen := map[time.Duration]bool{}
	for range 200 {
		d := p.WithJitter(1)
		if d < 2*time.Second || d > 3*time.Second {
			t.Fatalf("2 saniyelik bekleme %s oldu", d)
		}
		seen[d] = true
	}
	if len(seen) < 100 {
		t.Fatalf("200 beklemede yalnızca %d farklı değer çıktı", len(seen))
	}
}

func TestSleepStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if err := Sleep(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("hata = %v, beklenen context.Canceled", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("iptal edilen bekleme hemen dönmedi")
	}
}
