package llm_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

func counts(m llm.Model) string {
	text := ""
	for _, s := range m.Stats() {
		if (s.Count > 0) != (s.Seconds > 0) {
			return fmt.Sprintf("%s: %d iş, %f saniye", s.Status, s.Count, s.Seconds)
		}
		text += fmt.Sprintf("%s %d ", s.Status, s.Count)
	}
	return text
}

// Her iş tam bir kez sayılır; tekrar ve düzeltme ayrı iş değildir.
func TestStats(t *testing.T) {
	ok, bad := streams("end_turn", smsJSON), streams("end_turn", `{"sms_body":`)
	for name, c := range map[string]struct {
		steps []step
		want  string
	}{
		"ilk seferde":    {[]step{ok}, "ok 1 corrected 0 invalid 0 error 0 "},
		"tekrar denendi": {[]step{fails(429), fails(500), ok}, "ok 1 corrected 0 invalid 0 error 0 "},
		"düzelttirildi":  {[]step{bad, ok}, "ok 0 corrected 1 invalid 0 error 0 "},
		"düzelmedi":      {[]step{bad}, "ok 0 corrected 0 invalid 1 error 0 "},
		"şemaya uymadı":  {[]step{streams("schema_enforcement_failed", "")}, "ok 0 corrected 0 invalid 1 error 0 "},
		"reddetti":       {[]step{streams("refusal", "")}, "ok 0 corrected 0 invalid 0 error 1 "},
		"ulaşılamadı":    {[]step{fails(529)}, "ok 0 corrected 0 invalid 0 error 1 "},
		"yanlış key":     {[]step{fails(401)}, "ok 0 corrected 0 invalid 0 error 1 "},
		"düzeltme kesik": {[]step{bad, fails(400)}, "ok 0 corrected 0 invalid 0 error 1 "},
		"akarken koptu":  {[]step{after(`{"sms_body":"Merhaba`, drops)}, "ok 0 corrected 0 invalid 0 error 1 "},
	} {
		t.Run(name, func(t *testing.T) {
			f := claude(t, quick, c.steps...)
			var s screen
			_, _ = f.client.Write(t.Context(), llm.Job{Channel: "sms"}, s.output(nil))
			if got := counts(f.client); got != c.want {
				t.Fatalf("%s, beklenen %s", got, c.want)
			}
		})
	}
}

// Claude'un sonucu olmayan işler ve mock sayılmaz.
func TestStatsIgnoreOurOwnFailures(t *testing.T) {
	const none = "ok 0 corrected 0 invalid 0 error 0 "
	f := claude(t, quick, streams("end_turn", smsJSON))
	var s screen
	_, err := f.client.Write(t.Context(), llm.Job{Channel: "sms"}, s.output(func(campaign.Text) ([]string, error) {
		return nil, errors.New("veritabanı koptu")
	}))
	if err == nil || counts(f.client) != none {
		t.Errorf("veritabanı hatası: %s (%v)", counts(f.client), err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.client.Write(gone, llm.Job{Channel: "sms"}, s.output(nil)); err == nil || counts(f.client) != none {
		t.Errorf("tarayıcı kapandı: %s (%v)", counts(f.client), err)
	}
	if _, err := (llm.Mock{}).Audience(t.Context(), "Herkese duyuru"); err != nil || counts(llm.Mock{}) != none {
		t.Errorf("mock: %s (%v)", counts(llm.Mock{}), err)
	}
}
