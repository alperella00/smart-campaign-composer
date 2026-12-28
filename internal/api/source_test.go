package api_test

import (
	"fmt"
	"testing"

	"smart-campaign-composer/internal/campaign"
)

const haiku = "claude-haiku-5-5"

func (f fixture) expectSources(step string, got reply, rule, sms, email string) {
	f.t.Helper()
	want := [3]string{rule, sms, email}
	notice := ""
	if rule == "mock" {
		notice = campaign.MockNotice
	}
	if got.status != 200 || [3]string{got.RuleSource, got.SMSSource, got.EmailSource} != want || got.Notice != notice {
		f.t.Fatalf("%s: kitle, SMS, email kaynağı %q beklenirken %+v", step, want, got)
	}
}

// Key'siz açılan taslak, key eklenip yeniden başlatılan uygulamada devam eder. Mock'un
// çıkardığı kitle Claude'unmuş gibi görünmez, uyarısı da kaybolmaz.
func TestSourcesAcrossRestartWithKey(t *testing.T) {
	f, _ := setup(t)
	c := f.create("İzmir'deki müşterilere %30 indirim")
	f.expectSources("mock ile brief", c, "mock", "", "")

	withKey := f.withClaude(claude(t, sms("Selam, %30 indirim")))
	f.expectSources("key ile SMS", withKey.generate(t.Context(), c.ID, write(1, "sms")).reply, "mock", haiku, "")
	f.expectSources("yine key'siz email", f.generate(t.Context(), c.ID, write(2, "email")).reply, "mock", haiku, "mock")

	withKey = f.withClaude(claude(t, says(okIzmir)))
	f.expectSources("key ile yeni brief", withKey.changeBrief(c.ID, 3, "İzmir'dekilere %40"), haiku, "", "")
}

// Her satır öncekinin üstüne yapılır; kaynak yalnızca metni gerçekten değişen kanalda değişir.
func TestHandEditSources(t *testing.T) {
	f, _ := setup(t)
	id := f.create("İzmir'deki müşterilere %30 indirim").ID
	withKey := f.withClaude(claude(t, sms("Selam, %30 indirim")))
	withKey.generate(t.Context(), id, write(1, "sms"))
	email := f.generate(t.Context(), id, write(2, "email"))
	version := 3
	edit := func(name, fields, sms, email string) {
		t.Helper()
		f.expectSources(name, f.edit(id, fmt.Sprintf(`{"version":%d,%s}`, version, fields)), "mock", sms, email)
		version++
	}

	edit("kanal seçimi", `"send_sms":false`, haiku, "mock")
	edit("aynı SMS", `"sms_body":"Selam, %30 indirim"`, haiku, "mock")
	edit("aynı email", fmt.Sprintf(`"email_subject":%q,"email_body":%q`, email.Subject, email.Body), haiku, "mock")
	edit("yeni SMS, aynı konu", fmt.Sprintf(`"send_sms":true,"sms_body":"Selam!","email_subject":%q`, email.Subject), "human", "mock")
	edit("yalnız konu", `"email_subject":"Yeni konu"`, "human", "human")

	f.expectSources("yeniden SMS", withKey.generate(t.Context(), id, write(version, "sms")).reply, "mock", haiku, "human")
	version++
	f.expectSources("yeniden email", f.generate(t.Context(), id, write(version, "email")).reply, "mock", haiku, "mock")
	version++
	edit("yalnız gövde", `"email_body":"Yeni gövde"`, haiku, "human")
	edit("ikisi birden", `"sms_body":"Son hali","email_body":"Son hali"`, "human", "human")

	before := f.content(id)
	failed := f.withClaude(claude(t, answer{200, "refusal", ""})).generate(t.Context(), id, write(version, "sms"))
	if failed.last() != "error" || f.content(id) != before {
		t.Fatalf("başarısız üretim: %+v\nönce  %s\nsonra %s", failed, before, f.content(id))
	}
}
