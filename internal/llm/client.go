package llm

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/shared"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/campaign"
)

// maxRetries, cevap gelmeden biten aynı isteğin kaç kez daha gönderileceğidir.
const maxRetries = 2

// Limits, sürelerdir. Testler kısaltabilsin diye dışarıdan verilir.
type Limits struct {
	Request time.Duration  // tek istek
	Total   time.Duration  // tekrarlar, beklemeler ve düzeltme dahil hepsi
	Retry   backoff.Policy // tekrarlar arasındaki bekleme
}

// Default: toplam süre üretim kilidinden (2 dakika) kısadır.
var Default = Limits{
	Request: 45 * time.Second,
	Total:   90 * time.Second,
	Retry:   backoff.Policy{Base: time.Second, Max: 2 * time.Second},
}

// Model, Claude veya onun yerine geçen mock'tur.
type Model interface {
	Name() string // kitlenin ve metnin kaynağı olarak kaydedilir
	Audience(ctx context.Context, brief string) (Audience, error)
	Write(ctx context.Context, job Job, out Output) (campaign.Text, error)
	Stats() []Stat // /metrics için
}

const defaultModel = "claude-haiku-5-5"

// Open, key varsa Claude'u, yoksa mock'u açar. Seçim bir kez yapılır: Claude hata verirse
// mock'a geçilmez, yoksa pazarlamacı mock'un cevabını Claude'un sanabilirdi. options'ı eval
// istekleri kaydetmek için verir.
func Open(key, model string, options ...option.RequestOption) Model {
	key, model = strings.TrimSpace(key), strings.TrimSpace(model)
	if key == "" {
		return Mock{Pause: 40 * time.Millisecond}
	}
	if model == "" {
		model = defaultModel
	}
	return New(key, model, Default, options...)
}

type Client struct {
	api    anthropic.Client
	model  string
	limits Limits
	stats  stats
}

// New. Kütüphanenin kendi tekrarı kapalıdır; açık olsaydı istek sayısı ve süre sınırı aşılırdı.
func New(key, model string, limits Limits, options ...option.RequestOption) *Client {
	options = append([]option.RequestOption{option.WithAPIKey(key), option.WithMaxRetries(0)}, options...)
	return &Client{api: anthropic.NewClient(options...), model: model, limits: limits}
}

func (c *Client) Name() string { return c.model }

// Audience, brief'ten kitle kuralını veya pazarlamacıya sorulacak soruyu alır. Hata ya
// *Failure'dır ya da isteyen vazgeçtiği için ctx'in hatasıdır.
func (c *Client) Audience(ctx context.Context, brief string) (Audience, error) {
	params, err := AudienceRequest(c.model, brief)
	if err != nil {
		return Audience{}, err
	}
	return ask(ctx, c, params, c.whole, func() {}, ReadAudience)
}

// attempt tek bir istektir: cevap ya bir bütün gelir (whole) ya akar (stream).
type attempt func(context.Context, anthropic.MessageNewParams) (*anthropic.Message, error)

// ask isteği gönderir, cevabı read ile okur. Kullanılamayan cevap için bir hak vardır:
// ya düzelttirilir ya aynı istek yeniden gider, ikisi birden olmaz. restart o anda çağrılır.
func ask[T any](caller context.Context, c *Client, params anthropic.MessageNewParams, once attempt, restart func(), read func(Answer) (T, error)) (done T, failed error) {
	second := false
	defer func(start time.Time) { c.stats.record(second, failed, time.Since(start)) }(time.Now())
	ctx, cancel := context.WithTimeout(caller, c.limits.Total)
	defer cancel()
	for ; ; second = true {
		var none T
		message, err := c.send(ctx, params, once)
		if caller.Err() != nil {
			return none, caller.Err()
		}
		if err != nil {
			return none, err
		}
		answer := answerOf(message)
		result, err := read(answer)
		var failure *Failure
		if err == nil || second || !errors.As(err, &failure) {
			return result, err
		}
		switch {
		case failure.Problem == Unenforced, failure.Problem == Invalid && answer.Text == "":
			// Gösterilecek bir metin yok, aynı istek yeniden gider.
		case failure.Problem == Invalid:
			problem, err := json.Marshal(map[string]string{"problem": failure.Detail})
			if err != nil {
				return none, err
			}
			params.Messages = append(params.Messages, message.ToParam(),
				anthropic.NewUserMessage(anthropic.NewTextBlock(string(problem))))
		default:
			return none, err
		}
		slog.Info("LLM cevabı kullanılamadı, bir kez daha isteniyor", "tür", failure.Problem, "ayrıntı", failure.Detail)
		restart()
	}
}

// send isteği gönderir; geçici hatada bekleyip tekrar dener. Kalan süreye sığmayan
// bekleme hiç başlamaz, hata hemen döner.
func (c *Client) send(ctx context.Context, params anthropic.MessageNewParams, once attempt) (*anthropic.Message, error) {
	for attempt := 0; ; attempt++ {
		message, err := once(ctx, params)
		if err == nil {
			return message, nil
		}
		failure, atLeast := classify(err)
		if failure.Problem != Unavailable || attempt == maxRetries {
			return nil, failure
		}
		wait := max(c.limits.Retry.WithJitter(attempt), atLeast)
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait {
			return nil, failure
		}
		if backoff.Sleep(ctx, wait) != nil {
			return nil, failure
		}
	}
}

func (c *Client) whole(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, c.limits.Request)
	defer cancel()
	return c.api.Messages.New(ctx, params)
}

// classify hatayı türüne ayırır; Claude Retry-After verdiyse en kısa beklemeyi de döner.
func classify(err error) (*Failure, time.Duration) {
	var known *Failure
	if errors.As(err, &known) {
		return known, 0
	}
	var refused *anthropic.Error
	if !errors.As(err, &refused) { // bağlantı hatası veya zaman aşımı
		return &Failure{Unavailable, "Claude'a ulaşılamadı, biraz sonra tekrar deneyin", err}, 0
	}
	switch code := refused.StatusCode; {
	case code == http.StatusTooManyRequests || code >= 500 || code == http.StatusOK && passing(refused.Type()):
		var wait time.Duration
		if refused.Response != nil {
			header := refused.Response.Header
			wait = backoff.RetryAfter(header.Get("Retry-After"), header.Get("Date"), time.Now())
		}
		return &Failure{Unavailable, "Claude şu an yoğun, biraz sonra tekrar deneyin", err}, wait
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return &Failure{Unauthorized, "Claude API key'i geçersiz veya yetkisiz, ANTHROPIC_API_KEY ayarını kontrol edin", err}, 0
	default:
		return &Failure{BadRequest, "Claude isteği kabul etmedi", err}, 0
	}
}

// passing: akış 200 ile başladıktan sonra gelen hatanın HTTP kodu yoktur, türü yazar.
func passing(kind shared.ErrorType) bool {
	switch kind {
	case shared.ErrorTypeRateLimitError, shared.ErrorTypeOverloadedError, shared.ErrorTypeAPIError, shared.ErrorTypeTimeoutError:
		return true
	}
	return false
}
