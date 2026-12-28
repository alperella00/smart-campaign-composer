package api_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/campaign"
)

func (f fixture) start(id int64, version int) campaign.Generation {
	f.t.Helper()
	g, err := campaign.StartGeneration(f.t.Context(), f.db, id, version)
	if err != nil {
		f.t.Fatal(err)
	}
	return g
}

// row, kampanya satırının tamamıdır; "hiçbir şey değişmedi" demek için kullanılır.
func (f fixture) row(id int64) string {
	f.t.Helper()
	var row string
	if err := f.db.QueryRow(f.t.Context(), "SELECT to_jsonb(c)::text FROM campaigns c WHERE id = $1", id).Scan(&row); err != nil {
		f.t.Fatal(err)
	}
	return row
}

func expectCode(t *testing.T, err error, want campaign.Code) {
	t.Helper()
	var rejection *campaign.Rejection
	if !errors.As(err, &rejection) || rejection.Code != want {
		t.Fatalf("hata %v, beklenen %s", err, want)
	}
}

func parseRule(t *testing.T, raw string) audience.Rule {
	t.Helper()
	rule, err := audience.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

// shouted, sabit değerleri Haiku'nun yazabileceği gibi büyük harfle yazar.
func shouted(rule string) string {
	return strings.NewReplacer(`"filtered"`, `"Filtered"`, `"city"`, `"City"`, `"in"`, `"IN"`).Replace(rule)
}

func smsText(s string) campaign.Text { return campaign.Text{SMSBody: &s} }

func TestOneGenerationAtATime(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	generations, errs := make([]campaign.Generation, 10), make([]error, 10)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { generations[i], errs[i] = campaign.StartGeneration(t.Context(), f.db, id, 1) })
	}
	wg.Wait()
	winner := -1
	for i, err := range errs {
		if err != nil {
			expectCode(t, err, campaign.Busy)
		} else if winner >= 0 {
			t.Fatal("iki üretim birden başladı")
		} else {
			winner = i
		}
	}
	if winner < 0 {
		t.Fatal("hiçbir üretim başlamadı")
	}

	// Sürüm güncel olduğu için neden "sürüm eski" değildir; yenilemek işe yaramazdı.
	before := f.row(id)
	if got := f.edit(id, `{"version":1,"sms_body":"Elle"}`); got.status != 409 || got.Code != "generating" {
		t.Fatalf("üretim sürerken düzenleme: %+v", got)
	}
	if got := f.approve(id, `{"version":1}`); got.status != 409 || got.Code != "generating" {
		t.Fatalf("üretim sürerken onay: %+v", got)
	}
	if after := f.row(id); after != before {
		t.Fatalf("reddedilen istek satırı değiştirdi\nönce  %s\nsonra %s", before, after)
	}

	// Üretim başarısız: tarayıcı kapanmış olsa da kilit açılır, aynı sürüm geçerli kalır.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := generations[winner].Release(gone); err != nil {
		t.Fatal(err)
	}
	if got := f.edit(id, `{"version":1,"sms_body":"Elle"}`); got.status != 200 || got.Version != 2 {
		t.Fatalf("başarısız üretimden sonra düzenleme: %+v", got)
	}
}

func TestGenerationNeedsTheSeenDraft(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	f.edit(id, `{"version":1,"sms_body":"Diğer sekmede elle yazıldı"}`)
	before := f.row(id)
	_, err := campaign.StartGeneration(t.Context(), f.db, id, 1)
	expectCode(t, err, campaign.StaleVersion)
	if after := f.row(id); after != before { // metin durur, kilit de alınmaz
		t.Fatalf("eski sürüm satırı değiştirdi\nönce  %s\nsonra %s", before, after)
	}
	_, err = campaign.StartGeneration(t.Context(), f.db, id+1000, 1)
	expectCode(t, err, campaign.NotFound)

	if got := f.approve(id, `{"version":2}`); got.status != 200 {
		t.Fatalf("onay: %+v", got)
	}
	before = f.row(id)
	_, err = campaign.StartGeneration(t.Context(), f.db, id, 2)
	expectCode(t, err, campaign.AlreadyApproved)
	if after := f.row(id); after != before {
		t.Fatalf("onaylı kampanya değişti\nönce  %s\nsonra %s", before, after)
	}
}

// Brief değiştir, üret, düzenle, onayla: her adım bir öncekinin döndürdüğü sürümle geçer.
func TestVersionsChainWithoutRefresh(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(cart30)
	c, err := f.start(id, 1).SaveBrief(t.Context(), "%40 indirim", parseRule(t, shouted(inIzmir)), "claude")
	if err != nil || c.Version != 2 || c.Brief != "%40 indirim" || c.SMSBody+c.EmailSubject+c.EmailBody != "" {
		t.Fatalf("yeni brief: %+v (%v)", c, err)
	}
	var clean bool // Claude'un yazdığı değil, düzeltilmiş kural kaydedilir
	if err := f.db.QueryRow(t.Context(), "SELECT rule = $2::jsonb FROM campaigns WHERE id = $1", id, inIzmir).Scan(&clean); err != nil || !clean {
		t.Fatalf("kayıtlı kural düzeltilmemiş: %s (%v)", c.Rule, err)
	}
	if got := f.approve(id, `{"version":2}`); got.status != 422 {
		t.Fatalf("metinsiz onay: %+v", got)
	}

	failed := f.start(id, c.Version)
	if err := failed.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c, err = f.start(id, c.Version).SaveText(t.Context(), smsText("%40 indirim"), "claude"); err != nil || c.Version != 3 {
		t.Fatalf("SMS: %+v (%v)", c, err)
	}
	subject, body := "Konu", "Metin"
	c, err = f.start(id, c.Version).SaveText(t.Context(), campaign.Text{EmailSubject: &subject, EmailBody: &body}, "claude")
	if err != nil || c.Version != 4 || c.SMSBody != "%40 indirim" || c.EmailSubject != subject || c.EmailBody != body || c.Brief != "%40 indirim" {
		t.Fatalf("email: %+v (%v)", c, err)
	}
	if got := f.edit(id, `{"version":4,"sms_body":"Elle"}`); got.status != 200 || got.Version != 5 {
		t.Fatalf("düzenleme: %+v", got)
	}
	if got := f.approve(id, `{"version":5}`); got.status != 200 || got.SMS != 2 || got.Email != 2 { // yeni kural: İzmir
		t.Fatalf("onay: %+v", got)
	}
}

// Kilidinin süresi dolan üretim geç biter. Araya giren işlemler ayrı ayrı denenir, çünkü
// her birini kayıttaki başka bir koşul yakalar.
func TestLateGeneration(t *testing.T) {
	f, _ := setup(t)
	saves := map[string]func(context.Context, campaign.Generation) (campaign.Campaign, error){
		"metin": func(ctx context.Context, g campaign.Generation) (campaign.Campaign, error) {
			return g.SaveText(ctx, smsText("Geç gelen metin"), "claude")
		},
		"brief": func(ctx context.Context, g campaign.Generation) (campaign.Campaign, error) {
			return g.SaveBrief(ctx, "Geç gelen brief", parseRule(t, cart30), "claude")
		},
	}
	for name, c := range map[string]struct {
		between string
		want    campaign.Code
	}{
		"düzenleme":       {"edit", campaign.StaleVersion},
		"onay":            {"approve", campaign.AlreadyApproved},
		"yeni üretim":     {"generate", campaign.Busy},
		"araya giren yok": {"", ""},
	} {
		for kind, save := range saves {
			t.Run(name+"/"+kind, func(t *testing.T) {
				f.t = t
				id := f.draft(inIzmir)
				late := f.start(id, 1)
				f.exec("UPDATE campaigns SET generating_until = clock_timestamp() - interval '1 second' WHERE id = $1", id)

				var newer campaign.Generation
				switch c.between {
				case "edit":
					if got := f.edit(id, `{"version":1,"sms_body":"Elle"}`); got.status != 200 {
						t.Fatalf("düzenleme: %+v", got)
					}
				case "approve":
					if got := f.approve(id, `{"version":1}`); got.status != 200 {
						t.Fatalf("onay: %+v", got)
					}
				case "generate":
					newer = f.start(id, 1)
				default: // ezilecek bir şey yok, sağlam metin atılmaz
					if got, err := save(t.Context(), late); err != nil || got.Version != 2 {
						t.Fatalf("geç kayıt: %+v (%v)", got, err)
					}
					return
				}
				before := f.row(id)
				_, err := save(t.Context(), late)
				expectCode(t, err, c.want)
				if after := f.row(id); after != before {
					t.Fatalf("geç üretim satırı değiştirdi\nönce  %s\nsonra %s", before, after)
				}
				if c.between != "generate" {
					return
				}
				if err := late.Release(t.Context()); err != nil {
					t.Fatal(err)
				}
				if after := f.row(id); after != before {
					t.Fatalf("geç üretim yeninin kilidini açtı\nönce  %s\nsonra %s", before, after)
				}
				if got, err := save(t.Context(), newer); err != nil || got.Version != 2 {
					t.Fatalf("yeni üretimin kaydı: %+v (%v)", got, err)
				}
			})
		}
	}
}
