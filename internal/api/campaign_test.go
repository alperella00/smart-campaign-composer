package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/llm"
	"smart-campaign-composer/internal/migrations"
)

// Bütün testler bu saatle onaylar; gizlice bugünü okuyan kod yanlış kişileri seçer.
var now = time.Date(2018, 6, 15, 12, 0, 0, 0, time.UTC)

const (
	inIzmir  = `{"audience":"filtered","conditions":[{"type":"city","op":"in","values":["İzmir"]}]}`
	cart30   = `{"audience":"filtered","conditions":[{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":30}]}`
	everyone = `{"audience":"all","conditions":[]}`
)

type fixture struct {
	t   *testing.T
	db  *pgxpool.Pool
	url string
}

// setup, kimin seçileceği bilinen beş kişilik tabloyu kurar.
//
//	ayse    İzmir,  iki izin,    10 gün önce sepet
//	mehmet  İzmir,  yalnız SMS,  40 gün önce sepet
//	isimsiz İzmir,  yalnız email, 5 gün önce sepet
//	uzun    İzmir,  izin yok,    1 gün önce sepet
//	can     Ankara, iki izin,    onaydan 1 saniye sonra sepet
func setup(t *testing.T) (fixture, *url.URL) {
	t.Helper()
	target := dbtest.Schema(t)
	db := dbtest.Pool(t, target)
	if err := migrations.Run(t.Context(), db, migrations.Composer(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, db: db, url: serve(t, db, nil)}
	f.exec(`INSERT INTO cities VALUES ('İzmir'), ('Ankara')`)
	f.exec(`INSERT INTO users (first_name, email, phone, city, sms_consent, email_consent) VALUES
		('Ayşe', 'ayse@example.com', '+90 1', 'İzmir', true, true),
		('Mehmet', 'mehmet@example.com', '+90 2', 'İzmir', true, false),
		(NULL, 'isimsiz@example.com', '+90 3', 'İzmir', false, true),
		('Abdurrahmangazi Muhammed', 'uzun@example.com', '+90 4', 'İzmir', false, false),
		('Can', 'can@example.com', '+90 5', 'Ankara', true, true)`)
	f.exec(`INSERT INTO user_events (user_id, event_type, occurred_at)
		SELECT u.id, 'cart_add', $1::timestamptz - ago FROM (VALUES
			('ayse', interval '10 days'), ('mehmet', interval '40 days'), ('isimsiz', interval '5 days'),
			('uzun', interval '1 day'), ('can', interval '-1 second')) AS v (name, ago)
		JOIN users u ON u.email = v.name || '@example.com'`, now)
	return f, target
}

// serve, change verilmezse mock LLM'li sunucuyu açar.
func serve(t *testing.T, db *pgxpool.Pool, change func(*api.Server)) string {
	t.Helper()
	s := api.New(t.Context(), db, llm.Mock{})
	s.Now = func(context.Context) (time.Time, error) { return now, nil }
	if change != nil {
		change(s)
	}
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	return server.URL
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// draft, metinleri hazır bir taslak açar. rule boşsa kitle belirlenmemiştir.
func (f fixture) draft(rule string) int64 {
	f.t.Helper()
	var id int64
	err := f.db.QueryRow(f.t.Context(), `INSERT INTO campaigns (brief, rule, sms_body, email_subject, email_body)
		VALUES ('%30 indirim hatırlat', nullif($1, '')::jsonb, 'Merhaba {{first_name}}, %30 indirim!', '{{city}} için %30', '{{first_name}}, sepetin bekliyor.')
		RETURNING id`, rule).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

type reply struct {
	status     int
	Code       string    `json:"code"`
	Error      string    `json:"error"`
	Problems   []string  `json:"problems"`
	Warnings   []string  `json:"warnings"`
	Version    int       `json:"version"`
	ApprovedAt time.Time `json:"approved_at"`
	SMS        int       `json:"sms"`
	Email      int       `json:"email"`

	ID          int64           `json:"id"`
	Rule        json.RawMessage `json:"rule"`
	Reach       audience.Reach  `json:"reach"`
	RuleSource  string          `json:"rule_source"`
	SMSSource   string          `json:"sms_source"`
	EmailSource string          `json:"email_source"`
	Notice      string          `json:"notice"`
}

func call(ctx context.Context, method, address, body string) (reply, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader([]byte(body)))
	if err != nil {
		return reply{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer func() { _ = res.Body.Close() }()
	got := reply{status: res.StatusCode}
	return got, json.NewDecoder(res.Body).Decode(&got)
}

func (f fixture) approve(id int64, body string) reply {
	f.t.Helper()
	got, err := call(f.t.Context(), "POST", fmt.Sprintf("%s/api/campaigns/%d/approve", f.url, id), body)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f fixture) edit(id int64, body string) reply {
	f.t.Helper()
	got, err := call(f.t.Context(), "PATCH", fmt.Sprintf("%s/api/campaigns/%d", f.url, id), body)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// messages, oluşan mesajları "kanal alıcı | konu | metin" diye sıralı döner.
func (f fixture) messages(id int64) []string {
	f.t.Helper()
	rows, err := f.db.Query(f.t.Context(), `SELECT channel || ' ' || recipient || ' | ' || subject || ' | ' || body
		FROM messages WHERE campaign_id = $1 AND status = 'queued'`, id)
	if err != nil {
		f.t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		f.t.Fatal(err)
	}
	slices.Sort(all)
	return all
}

func (f fixture) expectDraft(id int64) {
	f.t.Helper()
	var status string
	if err := f.db.QueryRow(f.t.Context(), "SELECT status FROM campaigns WHERE id = $1", id).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	if got := f.messages(id); status != "draft" || len(got) != 0 {
		f.t.Fatalf("durum %s, %d mesaj; taslak ve mesajsız kalmalıydı", status, len(got))
	}
}

// waitBlocked, bir sorgunun kilit beklediği anı yakalar.
func (f fixture) waitBlocked() {
	f.t.Helper()
	for range 200 {
		var blocked bool
		if err := f.db.QueryRow(f.t.Context(), "SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted)").Scan(&blocked); err != nil {
			f.t.Fatal(err)
		}
		if blocked {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("istek kilitte beklemedi")
}

func TestConcurrentApprovals(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	var wg sync.WaitGroup
	replies := make([]reply, 10)
	for i := range replies {
		wg.Go(func() { replies[i] = f.approve(id, `{"version":1}`) })
	}
	wg.Wait()
	for _, r := range replies {
		if r.status != 200 || r.SMS != 2 || r.Email != 2 || !r.ApprovedAt.Equal(now) {
			t.Fatalf("onay sonucu: %+v", r)
		}
	}
	if got := f.messages(id); len(got) != 4 {
		t.Fatalf("mesajlar: %q", got)
	}

	// Başka sekmedeki düzenleme kaydedilirken gelen onay, onu görmeden geçmemeli.
	id = f.draft(inIzmir)
	tx, err := f.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "UPDATE campaigns SET sms_body = 'Görülmemiş', version = version + 1 WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	var late reply
	wg.Go(func() { late = f.approve(id, `{"version":1}`) })
	f.waitBlocked()
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if late.status != 409 || late.Code != "stale_version" {
		t.Fatalf("eski sürümün onayı: %+v", late)
	}
	f.expectDraft(id)
}

func TestApprovalWritesTheRightPeople(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(cart30)
	rule, err := audience.Parse([]byte(cart30))
	if err != nil {
		t.Fatal(err)
	}
	shown, err := audience.Count(t.Context(), f.db, rule, now)
	if err != nil {
		t.Fatal(err)
	}
	got := f.approve(id, `{"version":1}`)
	if got.status != 200 || got.SMS != shown.SMS || got.Email != shown.Email || !got.ApprovedAt.Equal(now) {
		t.Fatalf("onay %+v, ekrandaki sayım %+v", got, shown)
	}
	want := []string{
		"email ayse@example.com | İzmir için %30 | Ayşe, sepetin bekliyor.",
		"email isimsiz@example.com | İzmir için %30 | Değerli müşterimiz, sepetin bekliyor.",
		"sms +90 1 |  | Merhaba Ayşe, %30 indirim!",
	}
	if m := f.messages(id); !slices.Equal(m, want) {
		t.Fatalf("mesajlar\n%s\nbeklenen\n%s", strings.Join(m, "\n"), strings.Join(want, "\n"))
	}

	id = f.draft(cart30)
	f.edit(id, `{"version":1,"send_email":false,"email_body":"{{bozuk}}"}`) // kapalı kanalın hatası durdurmaz
	if got := f.approve(id, `{"version":2}`); got.status != 200 || got.SMS != 1 || got.Email != 0 {
		t.Fatalf("yalnız SMS: %+v", got)
	}
	if m := f.messages(id); !slices.Equal(m, want[2:]) {
		t.Fatalf("yalnız SMS: %q", m)
	}
}

func TestRejectedApprovals(t *testing.T) {
	f, _ := setup(t)
	const nobody = `{"audience":"filtered","conditions":[{"type":"gender","value":"male"}]}`
	for name, c := range map[string]struct {
		rule, edit, approve string
		status              int
		want                string
	}{
		"eski sürüm":          {inIzmir, `{"version":1,"sms_body":"Yeni"}`, `{"version":1}`, 409, "stale_version"},
		"ek onay eksik":       {everyone, "", `{"version":1}`, 409, "needs_confirm_all"},
		"kimse yok":           {nobody, "", `{"version":1}`, 422, "ulaşılabilen kimse yok"},
		"kural yok":           {"", "", `{"version":1}`, 422, "Kitle belirlenmemiş"},
		"bozuk kural":         {`{"audience":"filtered","conditions":[]}`, "", `{"version":1}`, 422, "kuralı geçersiz"},
		"kanal seçilmemiş":    {inIzmir, `{"version":1,"send_sms":false,"send_email":false}`, `{"version":2}`, 422, "bir kanal"},
		"boş metin":           {inIzmir, `{"version":1,"sms_body":"  "}`, `{"version":2}`, 422, "SMS boş"},
		"bilinmeyen değişken": {inIzmir, `{"version":1,"email_body":"{{coupon}}"}`, `{"version":2}`, 422, "{{coupon}}"},
		"değişkene ek":        {inIzmir, `{"version":1,"sms_body":"{{first_name}}'e özel"}`, `{"version":2}`, 422, "ek getirilemez"},
		"yarım değişken":      {inIzmir, `{"version":1,"email_subject":"{{city"}`, `{"version":2}`, 422, "yarım"},
		"uzun konu":           {inIzmir, `{"version":1,"email_subject":"` + strings.Repeat("ş", 81) + `"}`, `{"version":2}`, 422, "Email konusu 2 kişide 80"},
	} {
		t.Run(name, func(t *testing.T) {
			f.t = t
			id := f.draft(c.rule)
			if c.edit != "" {
				if got := f.edit(id, c.edit); got.status != 200 {
					t.Fatalf("düzenleme: %+v", got)
				}
			}
			got := f.approve(id, c.approve)
			if reason := got.Code + " " + strings.Join(got.Problems, " "); got.status != c.status || !strings.Contains(reason, c.want) {
				t.Fatalf("%+v; beklenen %d, %q", got, c.status, c.want)
			}
			f.expectDraft(id)
		})
	}
	f.t = t
	if got := f.approve(f.draft(everyone), `{"version":1,"confirm_all":true}`); got.status != 200 || got.SMS != 3 || got.Email != 3 {
		t.Fatalf("ek onaylı herkes: %+v", got)
	}
}

func TestEdits(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	got := f.edit(id, `{"version":1,"sms_body":"%25 indirim: ornek.com/firsat"}`)
	if got.status != 200 || got.Version != 2 || got.Problems == nil || len(got.Problems) != 0 || len(got.Warnings) != 3 ||
		!strings.Contains(got.Warnings[0], "%25") || !strings.Contains(got.Warnings[1], "ornek.com/firsat") ||
		!strings.Contains(got.Warnings[2], "SMS'te %25, email'de %30") {
		t.Fatalf("düzenleme: %+v", got)
	}
	if got := f.edit(id, `{"version":1,"email_body":"Eski ekrandan"}`); got.status != 409 || got.Code != "stale_version" {
		t.Fatalf("eski sürümle düzenleme: %+v", got)
	}
	if got := f.approve(id, `{"version":2}`); got.status != 200 { // uyarı onayı durdurmaz
		t.Fatalf("onay: %+v", got)
	}
	before := f.messages(id)
	if got := f.edit(id, `{"version":2,"send_email":false,"sms_body":"Sonradan"}`); got.status != 409 || got.Code != "already_approved" {
		t.Fatalf("onaydan sonra düzenleme: %+v", got)
	}
	var body string
	if err := f.db.QueryRow(t.Context(), "SELECT sms_body FROM campaigns WHERE id = $1 AND send_email", id).Scan(&body); err != nil || body != "%25 indirim: ornek.com/firsat" {
		t.Fatalf("onaylı metin değişmiş: %q (%v)", body, err)
	}
	if after := f.messages(id); !slices.Equal(before, after) {
		t.Fatalf("mesajlar değişmiş: %q", after)
	}
}

// İki kanalı da alan kişi farklı indirim görecekse uyarı çıkar, onay yine de geçer.
// Taslaktaki email'in konusunda %30 yazar.
func TestDifferentDiscountsWarn(t *testing.T) {
	f, _ := setup(t)
	for name, c := range map[string]struct{ edit, want string }{
		"farklı oran":              {`"sms_body":"%40 indirim"`, "SMS'te %40, email'de %30"},
		"aynı oran, farklı yazım":  {`"sms_body":"yüzde 30 indirim, evet 30%"`, ""},
		"SMS'te oran yok":          {`"sms_body":"Sepetin bekliyor"`, ""},
		"email'de oran yok":        {`"sms_body":"%40 indirim","email_subject":"Sepetin"`, ""},
		"email kapalı":             {`"sms_body":"%40 indirim","send_email":false`, ""},
		"email'de fazladan oran":   {`"email_body":"Üyelere ek %10"`, "SMS'te %30, email'de %30 ve %10"},
		"SMS'te fazladan oran":     {`"sms_body":"%30, üyelere ek %10"`, "SMS'te %30 ve %10, email'de %30"},
		"oran email'in gövdesinde": {`"sms_body":"%40 indirim","email_subject":"Sepetin","email_body":"%20 indirim"`, "SMS'te %40, email'de %20"},
	} {
		t.Run(name, func(t *testing.T) {
			got := f.edit(f.draft(`{"audience":"all","conditions":[]}`), `{"version":1,`+c.edit+`}`)
			if got.status != 200 {
				t.Fatalf("düzenleme: %+v", got)
			}
			var found string
			for _, w := range got.Warnings {
				if strings.Contains(w, "farklı indirim görür") {
					found += w
				}
			}
			if (found == "") != (c.want == "") || !strings.Contains(found, c.want) {
				t.Fatalf("uyarı %q, beklenen %q", found, c.want)
			}
		})
	}
}

func TestSMSLimitCountsFilledCharacters(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	// SMS alacakların en uzun ismi Mehmet: 6 + boşluk + 152 "ş" + emoji = 160 karakter.
	// Byte sayılsaydı iki katını geçerdi. İzni olmayan 24 harfli kişi sınırı etkilememeli.
	text160 := "{{first_name}} " + strings.Repeat("ş", 152) + "🎉"
	text161 := "{{first_name}} " + strings.Repeat("ş", 153) + "🎉"

	f.edit(id, fmt.Sprintf(`{"version":1,"sms_body":%q}`, text161))
	got := f.approve(id, `{"version":2}`)
	if got.status != 422 || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "SMS 1 kişide 160 karakteri aşıyor, en uzunu 161 karakter") ||
		!strings.Contains(got.Problems[0], "Mehmet") {
		t.Fatalf("161 karakter: %+v", got)
	}
	f.expectDraft(id)
	f.edit(id, fmt.Sprintf(`{"version":2,"sms_body":%q}`, text160))
	if got := f.approve(id, `{"version":3}`); got.status != 200 || got.SMS != 2 {
		t.Fatalf("160 karakter: %+v", got)
	}
}

// "Onaylandı ama kuyruğa girmedi" olmaz (Karar 2).
func TestApprovalDiesHalfway(t *testing.T) {
	f, target := setup(t)
	id := f.draft(inIzmir)

	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Start(t)
	throughProxy := *target
	throughProxy.Host = proxy.Addr
	dying := f
	dying.url = serve(t, dbtest.Pool(t, &throughProxy), nil)

	lock, err := f.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Exec(t.Context(), "LOCK TABLE messages IN SHARE MODE"); err != nil { // yazma bekler
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var got reply
	wg.Go(func() { got = dying.approve(id, `{"version":1}`) })
	f.waitBlocked()
	proxy.Stop()
	wg.Wait()
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got.status != 500 {
		t.Fatalf("kopan onay: %+v", got)
	}
	f.expectDraft(id)
	if got := f.approve(id, `{"version":1}`); got.status != 200 || got.SMS != 2 || got.Email != 2 {
		t.Fatalf("tekrar onay: %+v", got)
	}
	if m := f.messages(id); len(m) != 4 {
		t.Fatalf("mesajlar: %q", m)
	}
}
