package llm

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"smart-campaign-composer/internal/campaign"
)

var (
	//go:embed metin.md
	textRules string
	//go:embed sms.schema.json
	smsSchema []byte
	//go:embed email.schema.json
	emailSchema []byte
)

// Job, tek kanalın metin üretimidir. Alanların hepsi kullanıcı mesajında gider.
type Job struct {
	Channel string          `json:"channel"` // "sms" veya "email"
	Brief   string          `json:"brief"`
	Rule    json.RawMessage `json:"rule"`
	// Yalnızca "Ne değişsin?"de doludur: kayıtlı metin ve istenen değişiklik.
	Current *campaign.Text `json:"current_text,omitempty"`
	Request string         `json:"request,omitempty"`
}

// Output, üretim sürerken olanları dışarı bildirir.
type Output struct {
	Show    func(field, text string) // önizlemeye eklenecek parça
	Restart func()                   // önizleme silinir, metin baştan yazılıyor
	// Check metindeki hataları döner. Boş liste metnin kaydedilebileceğini söyler.
	Check func(campaign.Text) ([]string, error)
}

// Write tek kanalın metnini yazdırır, yazıldıkça out.Show ile gösterir. Dönen metin
// kontrolden geçmiştir. Hata türleri Audience'taki gibidir.
func (c *Client) Write(ctx context.Context, job Job, out Output) (campaign.Text, error) {
	params, err := TextRequest(c.model, job)
	if err != nil {
		return campaign.Text{}, err
	}
	return ask(ctx, c, params, c.stream(job.Channel, out.Show), out.Restart, func(a Answer) (campaign.Text, error) {
		return readText(a, job.Channel, out.Check)
	})
}

// TextRequest metin isteğini kurar.
func TextRequest(model string, job Job) (anthropic.MessageNewParams, error) {
	schema := smsSchema
	if job.Channel == "email" {
		schema = emailSchema
	}
	return request(model, textRules, schema, job)
}

// textFields, kanalın cevabındaki alanlardır; akış sırası da budur.
func textFields(channel string) []string {
	if channel == "email" {
		return []string{"email_subject", "email_body"}
	}
	return []string{"sms_body"}
}

func readText(a Answer, channel string, check func(campaign.Text) ([]string, error)) (campaign.Text, error) {
	var text campaign.Text
	if err := a.finished(); err != nil {
		return text, err
	}
	var fields map[string]string
	decoder := json.NewDecoder(strings.NewReader(a.Text))
	if err := decoder.Decode(&fields); err != nil {
		return text, invalid("JSON okunamadı: %v", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return text, invalid("JSON'dan sonra fazladan metin var")
	}
	want := textFields(channel)
	for _, name := range want {
		if _, ok := fields[name]; !ok {
			return text, invalid("%s alanı eksik", name)
		}
	}
	if len(fields) != len(want) {
		return text, invalid("yalnızca %s yazılmalı", strings.Join(want, " ve "))
	}

	if channel == "email" {
		subject, body := fields["email_subject"], fields["email_body"]
		text = campaign.Text{EmailSubject: &subject, EmailBody: &body}
	} else {
		body := fields["sms_body"]
		text = campaign.Text{SMSBody: &body}
	}
	problems, err := check(text)
	if err != nil {
		return campaign.Text{}, err
	}
	if len(problems) > 0 {
		return campaign.Text{}, invalid("%s", strings.Join(problems, "\n"))
	}
	return text, nil
}

// stream, cevabı akarak alan istektir. Ekrana metin çıktıktan sonraki hata Interrupted
// olur ve tekrar denenmez; ondan öncekiler normal hatadır.
func (c *Client) stream(channel string, show func(field, text string)) attempt {
	return func(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
		ctx, cancel := context.WithTimeout(ctx, c.limits.Request)
		defer cancel()
		p := newPreview(channel, show)
		message, err := receive(c.api.Messages.NewStreaming(ctx, params), p.add)
		if err != nil && p.started {
			return nil, &Failure{Interrupted, "Metin yarıda kaldı", err}
		}
		return message, err
	}
}

// events, kütüphanenin akış nesnesinin kullandığımız kısmıdır.
type events interface {
	Next() bool
	Current() anthropic.MessageStreamEventUnion
	Err() error
	Close() error
}

// receive parçaları tek cevapta toplar, metin parçalarını geldikçe verir.
func receive(stream events, text func(string)) (*anthropic.Message, error) {
	defer func() { _ = stream.Close() }()
	var message anthropic.Message
	finished := false
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return nil, fmt.Errorf("akış okunamadı: %w", err)
		}
		if event.Type == "content_block_delta" && event.Delta.Type == "text_delta" {
			text(event.Delta.Text)
		}
		finished = finished || event.Type == "message_stop"
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	if !finished { // bağlantı temiz kapanmış görünse de cevap eksiktir
		return nil, io.ErrUnexpectedEOF
	}
	return &message, nil
}

// preview, yarım JSON'dan okunabilen metni çıkarır. Yalnızca ekrandaki önizleme içindir;
// kaydedilecek metin tamamlanan JSON'dan okunur.
type preview struct {
	fields  []field
	raw     string
	show    func(field, text string)
	started bool
}

type field struct {
	name    string
	pattern *regexp.Regexp
	shown   int // ekrana gitmiş byte sayısı
}

func newPreview(channel string, show func(field, text string)) *preview {
	p := &preview{show: show}
	for _, name := range textFields(channel) {
		// Yarım kalmış bir kaçış ("\u01") desene uymaz, devamı gelene kadar bekler.
		p.fields = append(p.fields, field{name: name,
			pattern: regexp.MustCompile(`"` + name + `"\s*:\s*"((?:[^"\\]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*)`)})
	}
	return p
}

// halfEmoji: emoji JSON'da iki parça yazılabilir, ilki tek başına okunamaz.
var halfEmoji = regexp.MustCompile(`\\u[dD][89abAB][0-9a-fA-F]{2}$`)

func (p *preview) add(delta string) {
	p.raw += delta
	for i := range p.fields {
		f := &p.fields[i]
		m := f.pattern.FindStringSubmatch(p.raw)
		if m == nil {
			continue
		}
		var text string
		if json.Unmarshal([]byte(`"`+halfEmoji.ReplaceAllString(m[1], "")+`"`), &text) != nil || len(text) <= f.shown {
			continue
		}
		p.started = true
		p.show(f.name, text[f.shown:])
		f.shown = len(text)
	}
}
