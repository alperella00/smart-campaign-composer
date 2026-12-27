package mockprovider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/mockprovider"
)

func noFaults(string, string, int) mockprovider.Answer { return mockprovider.Answer{} }

// inOrder, denemelere sırayla verilecek cevapları seçer; liste bitince kabul eder.
func inOrder(answers ...mockprovider.Answer) mockprovider.Plan {
	return func(_, _ string, attempt int) mockprovider.Answer {
		if attempt < len(answers) {
			return answers[attempt]
		}
		return mockprovider.Answer{}
	}
}

// start, mock'un gerçek açılışını yapar: tabloları kurar, sonra dinler. Aynı havuzla ikinci
// kez çağırmak mock'un yeniden başlamasıdır; bellekteki her şey sıfırlanır.
func start(t *testing.T, db *pgxpool.Pool, plan mockprovider.Plan, now func() time.Time) string {
	t.Helper()
	if err := migrations.Run(t.Context(), db, migrations.MockProvider(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	provider := mockprovider.New(db, plan)
	if now != nil {
		provider.Now = now
	}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	return server.URL
}

type response struct {
	status     int
	retryAfter string
	ID         int64
	Scope      string
}

func send(ctx context.Context, url, key string, m mockprovider.Message) (response, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return response{}, err
	}
	req.Header.Set("Idempotency-Key", key)
	req.GetBody = nil // Go kopan isteği kendiliğinden tekrar göndermesin
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return response{}, err
	}
	defer func() { _ = res.Body.Close() }()
	got := response{status: res.StatusCode, retryAfter: res.Header.Get("Retry-After")}
	return got, json.NewDecoder(res.Body).Decode(&got)
}

func mustSend(t *testing.T, url, key string, m mockprovider.Message) response {
	t.Helper()
	got, err := send(t.Context(), url, key, m)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// expectCounts kayıttaki istek ve kabul sayısına bakar.
func expectCounts(t *testing.T, db *pgxpool.Pool, requests, accepted int) {
	t.Helper()
	var gotRequests, gotAccepted int
	if err := db.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM requests), (SELECT count(*) FROM accepted)").
		Scan(&gotRequests, &gotAccepted); err != nil {
		t.Fatal(err)
	}
	if gotRequests != requests || gotAccepted != accepted {
		t.Fatalf("%d istek, %d kabul; beklenen %d istek, %d kabul", gotRequests, gotAccepted, requests, accepted)
	}
}

var hello = mockprovider.Message{Channel: "sms", To: "+90 000 000 00 01", Body: "Merhaba"}

func TestOneAcceptPerKey(t *testing.T) {
	db := dbtest.Pool(t, dbtest.MockSchema(t))
	url := start(t, db, noFaults, nil)

	var wg sync.WaitGroup
	replies := make([]response, 10)
	for i := range replies {
		wg.Go(func() {
			var err error
			if replies[i], err = send(t.Context(), url, "m1", hello); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, r := range replies {
		if r.status != http.StatusOK || r.ID == 0 || r.ID != replies[0].ID {
			t.Fatalf("cevaplar aynı kabul değil: %+v", replies)
		}
	}
	expectCounts(t, db, 10, 1)

	url = start(t, db, noFaults, nil)
	if again := mustSend(t, url, "m1", hello); again != replies[0] {
		t.Fatalf("yeniden açılınca %+v, ilk cevap %+v", again, replies[0])
	}
	otherPerson, otherText := hello, hello
	otherPerson.To, otherText.Body = "+90 000 000 00 02", "Başka metin"
	for _, m := range []mockprovider.Message{otherPerson, otherText} {
		if got := mustSend(t, url, "m1", m); got.status != http.StatusUnprocessableEntity {
			t.Fatalf("aynı anahtar, farklı mesaj: %+v", got)
		}
	}
	expectCounts(t, db, 13, 1)
}

func TestEveryAttemptIsRecorded(t *testing.T) {
	db := dbtest.Pool(t, dbtest.MockSchema(t))
	const slow = time.Second
	plan := inOrder(
		mockprovider.Answer{Status: 429, RetryAfter: 2 * time.Second},
		mockprovider.Answer{Status: 429, RetryAfter: 2 * time.Second, AsDate: true},
		mockprovider.Answer{Status: 500},
		mockprovider.Answer{Delay: slow},
	)
	var replies []response
	var sentAt []time.Time
	for range 4 {
		url := start(t, db, plan, nil) // her denemede yeniden başlar, kaçıncı deneme olduğunu unutmamalı
		sentAt = append(sentAt, time.Now())
		replies = append(replies, mustSend(t, url, "m1", hello))
	}
	if took := time.Since(sentAt[3]); took < slow {
		t.Errorf("yavaş cevap %s sürdü", took)
	}

	rows, err := db.Query(t.Context(), `SELECT status, coalesce(scope, ''), coalesce(retry_after, ''), arrived_at FROM requests ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		Status            int
		Scope, RetryAfter string
		ArrivedAt         time.Time
	}
	records, err := pgx.CollectRows(rows, pgx.RowToStructByPos[record])
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		status int
		scope  string
	}{{429, "message"}, {429, "message"}, {500, ""}, {200, ""}}
	if len(records) != len(want) {
		t.Fatalf("%d kayıt, beklenen %d", len(records), len(want))
	}
	for i, r := range records {
		if r.Status != want[i].status || r.Scope != want[i].scope {
			t.Errorf("%d. deneme: %+v, beklenen %+v", i+1, r, want[i])
		}
		if seen := replies[i]; seen.status != r.Status || seen.Scope != r.Scope || seen.retryAfter != r.RetryAfter {
			t.Errorf("%d. deneme: istemci %+v gördü, kayıt %+v", i+1, seen, r)
		}
		if late := r.ArrivedAt.Sub(sentAt[i]); late < -time.Millisecond || late > slow/2 {
			t.Errorf("%d. deneme gönderimden %s sonra gelmiş görünüyor", i+1, late)
		}
	}
	if records[0].RetryAfter != "2" {
		t.Errorf("saniye biçimi: %q", records[0].RetryAfter)
	}
	date, err := http.ParseTime(records[1].RetryAfter)
	if wait := date.Sub(records[1].ArrivedAt); err != nil || wait < 2*time.Second || wait > 3*time.Second {
		t.Errorf("tarih biçimi: %q (%v), geliş anından %s sonra", records[1].RetryAfter, err, wait)
	}
	expectCounts(t, db, 4, 1)
}

// Provider kabul eder ama istemcinin haberi olmaz; çift gönderim korumasının asıl sınavı.
func TestAcceptedWithoutClientKnowing(t *testing.T) {
	t.Run("mock bağlantıyı koparır", func(t *testing.T) {
		db := dbtest.Pool(t, dbtest.MockSchema(t))
		url := start(t, db, inOrder(mockprovider.Answer{Drop: true}), nil)
		if got, err := send(t.Context(), url, "m1", hello); err == nil {
			t.Fatalf("bağlantı kopmalıydı, cevap geldi: %+v", got)
		}
		expectCounts(t, db, 1, 1)
		if got := mustSend(t, url, "m1", hello); got.status != http.StatusOK {
			t.Fatalf("tekrar: %+v", got)
		}
		expectCounts(t, db, 2, 1)
	})

	t.Run("istemci beklemeden vazgeçer", func(t *testing.T) {
		db := dbtest.Pool(t, dbtest.MockSchema(t))
		url := start(t, db, noFaults, nil)
		// Tabloyu kilitleriz: istemci, mock tam kaydı yazarken vazgeçmiş olur.
		tx, err := db.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "LOCK TABLE requests"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		if got, err := send(ctx, url, "m1", hello); err == nil {
			t.Fatalf("istemci vazgeçmeliydi: %+v", got)
		}
		time.Sleep(100 * time.Millisecond) // sunucu istemcinin gittiğini fark etsin
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		// Aynı anahtar sıraya girer, yani bu cevap gelince ilk istek de bitmiştir.
		if got := mustSend(t, url, "m1", hello); got.status != http.StatusOK {
			t.Fatalf("tekrar: %+v", got)
		}
		expectCounts(t, db, 2, 1)
	})
}

func TestOwnRateLimit(t *testing.T) {
	db := dbtest.Pool(t, dbtest.MockSchema(t))
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) // durmuş saat: yavaş makine sonucu değiştirmez
	const planned = "+90 000 000 00 99"
	plan := func(_, to string, attempt int) mockprovider.Answer {
		if to == planned && attempt == 0 {
			return mockprovider.Answer{Status: 500}
		}
		return mockprovider.Answer{}
	}
	url := start(t, db, plan, func() time.Time { return now })

	first := mustSend(t, url, "m0", hello)
	for i := 1; i < 100; i++ {
		if got := mustSend(t, url, fmt.Sprintf("m%d", i), hello); got.status != http.StatusOK {
			t.Fatalf("%d. istek: %+v", i+1, got)
		}
	}
	faulty := mockprovider.Message{Channel: "sms", To: planned, Body: "Merhaba"}
	blocked := response{status: 429, retryAfter: "1", Scope: "account"}
	if got := mustSend(t, url, "m0", hello); got != blocked {
		t.Fatalf("101. istek, kabul edilmiş mesajın tekrarı: %+v", got)
	}
	if got := mustSend(t, url, "hatali", faulty); got != blocked {
		t.Fatalf("102. istek: %+v", got)
	}
	email := mockprovider.Message{Channel: "email", To: "a@example.com", Body: "Merhaba"}
	if got := mustSend(t, url, "e1", email); got.status != http.StatusOK {
		t.Fatalf("diğer kanal: %+v", got)
	}

	now = now.Add(time.Second)
	if got := mustSend(t, url, "m0", hello); got != first {
		t.Fatalf("süre dolunca %+v, ilk cevap %+v", got, first)
	}
	for _, want := range []int{500, 200} { // planlı hata sınır yüzünden atlanmadı
		if got := mustSend(t, url, "hatali", faulty); got.status != want {
			t.Fatalf("planlı hata: %+v, beklenen %d", got, want)
		}
	}
}

func TestFixedFaultRates(t *testing.T) {
	const people = 20000
	counts := map[string]int{}
	for i := range people {
		to := fmt.Sprintf("+90 000 %07d", i)
		first, second := mockprovider.FixedFaults("sms", to, 0), mockprovider.FixedFaults("sms", to, 1)
		kind := "sorunsuz"
		switch {
		case first.Status != 0:
			kind = fmt.Sprint(first.Status)
		case first.Delay > 0:
			kind = "yavaş"
		case first.Drop:
			kind = "kopan"
		}
		counts[kind]++
		if first.AsDate {
			counts["tarihli 429"]++
		}
		if first.Status == 429 && (first.RetryAfter < time.Second || first.RetryAfter > 3*time.Second) {
			t.Fatalf("Retry-After %s", first.RetryAfter)
		}
		if permanent := first.Status == 400; permanent != (second.Status == 400) || (!permanent && second != mockprovider.Answer{}) {
			t.Fatalf("%s: ilk %+v, ikinci %+v", to, first, second)
		}
	}
	for kind, percent := range map[string]float64{"429": 8, "tarihli 429": 4, "500": 5, "yavaş": 5, "kopan": 2, "400": 1, "sorunsuz": 79} {
		if got := float64(counts[kind]) * 100 / people; math.Abs(got-percent) > 1 {
			t.Errorf("%s: %%%.1f, beklenen %%%.0f", kind, got, percent)
		}
	}
}
