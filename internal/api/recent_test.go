package api_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestRecentCampaigns(t *testing.T) {
	f, _ := setup(t)
	list := func() []any {
		t.Helper()
		status, got := f.fetch("GET", "/api/campaigns", "")
		if status != 200 {
			t.Fatalf("%d: %v", status, got)
		}
		return got["campaigns"].([]any)
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("hiç kampanya yokken: %v", got)
	}

	f.draft(inIzmir) // 21 kampanyadan en eskisi, listeye girmez
	first, second := f.draft(inIzmir), f.draft(inIzmir)
	f.approve(first, `{"version":1}`)
	f.approve(second, `{"version":1}`)
	// Yalnızca ilkinin bir SMS'i ve bütün email'leri gönderildi.
	f.exec(`UPDATE messages SET status = 'sent', first_claimed_at = now(), finish_reason = 'accepted'
		WHERE campaign_id = $1 AND (channel = 'email' OR id = (SELECT min(id) FROM messages WHERE campaign_id = $1 AND channel = 'sms'))`, first)
	for range 18 {
		f.draft(inIzmir)
	}
	f.exec("UPDATE campaigns SET brief = repeat('ş', 300) WHERE id = $1", first+19)

	got := list()
	if len(got) != 20 {
		t.Fatalf("%d kampanya döndü", len(got))
	}
	for i, item := range got {
		c := item.(map[string]any)
		id := int64(c["id"].(float64))
		if id != first+19-int64(i) {
			t.Fatalf("%d. sırada %d var", i, id)
		}
		view := f.show(id)
		for _, field := range []string{"status", "approved_at"} {
			if c[field] != view[field] {
				t.Errorf("%d: %s = %v, kampanyanın kendisinde %v", id, field, c[field], view[field])
			}
		}
		for _, channel := range []string{"sms", "email"} {
			listed := fmt.Sprint(c[channel+"_sent"], c[channel+"_total"])
			if own := fmt.Sprint(counts(view, channel)["sent"], total(view, channel)); listed != own {
				t.Errorf("%d: %s listede %s, kampanyanın kendisinde %s", id, channel, listed, own)
			}
		}
	}
	oldest := got[19].(map[string]any)
	if oldest["sms_sent"] != 1.0 || oldest["sms_total"] != 2.0 || oldest["email_sent"] != 2.0 || oldest["status"] != "sending" {
		t.Errorf("gönderilen kampanya: %v", oldest)
	}
	if brief := got[0].(map[string]any)["brief"]; brief != strings.Repeat("ş", 200) {
		t.Errorf("uzun brief: %v", brief)
	}
}
