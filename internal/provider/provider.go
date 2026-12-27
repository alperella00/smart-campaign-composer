// Package provider, SMS/email sağlayıcısına HTTP isteği atar ve cevabı yorumlar (Karar 6).
// Veritabanına dokunmaz; ne yapılacağını söyler, yapan worker'dır.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// Timeout, bağlanmaktan cevabın son baytına kadar bir isteğin en uzun süresidir.
	Timeout = 10 * time.Second
	// idlePerHost, açık tutulan boş bağlantı sayısıdır. Go'nun varsayılanı 2'dir; fazlası
	// her istekten sonra kapanıp yeniden kurulurdu.
	idlePerHost = 32
	maxBody     = 64 << 10
	maxError    = 200
)

// Message, gönderilecek mesajdır. Key her denemede aynıdır (messages.id).
type Message struct {
	Key     string `json:"-"`
	Channel string `json:"channel"`
	To      string `json:"to"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
}

// Outcome, provider'ın mesajı alıp almadığıdır; deneme satırına bu yazılır.
type Outcome string

const (
	Accepted  Outcome = "accepted"
	Rejected  Outcome = "rejected"  // kesin almadı
	Uncertain Outcome = "uncertain" // almış olabilir
)

// Next, cevaptan sonra yapılacak iştir.
type Next string

const (
	Done          Next = "done"           // mesaj gitti
	Retry         Next = "retry"          // yalnızca bu mesaj bekleyip tekrar denenir
	GiveUp        Next = "give_up"        // tekrar denemek sonucu değiştirmez, mesaj biter
	PauseSettings Next = "pause_settings" // adres veya key yanlış: kanal durur, mesaj tekrar denenir
	PauseAccount  Next = "pause_account"  // hesabın sınırı doldu: kanal durur, mesaj tekrar denenir
)

// Result, bir denemenin sonucudur.
type Result struct {
	Outcome    Outcome
	Next       Next
	Status     int           // cevap hiç gelmediyse 0
	Error      string        // kabul edildiyse boş
	RetryAfter string        // başlık, geldiği haliyle
	Wait       time.Duration // Retry-After'ın istediği en kısa bekleme; 0 ise kendi aralığımız geçerli
}

type Client struct {
	url     string
	timeout time.Duration
	http    *http.Client
}

func New(baseURL string, timeout time.Duration) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = idlePerHost
	return &Client{
		url:     strings.TrimRight(baseURL, "/") + "/v1/messages",
		timeout: timeout,
		http: &http.Client{
			Transport: transport,
			// Yönlendirme izlenmez: mesaj bilmediğimiz bir adrese gitmesin.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Send tek bir istek atar. Hata dönmez, çünkü her hata da bir sonuçtur ve deneme satırına
// yazılır.
func (c *Client) Send(ctx context.Context, m Message) Result {
	body, err := json.Marshal(m)
	if err != nil {
		return Result{Outcome: Rejected, Next: GiveUp, Error: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	// Bağlantı hiç kurulamadıysa istek kesinlikle gitmemiştir.
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return Result{Outcome: Rejected, Next: PauseSettings, Error: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", m.Key)
	// Go, Idempotency-Key taşıyan isteği kopan bağlantıda kendiliğinden tekrar yollar. O tekrar
	// hız sınırına ve izin kontrolüne girmezdi. Gövdeyi yeniden okuyamazsa yollayamaz.
	req.GetBody = nil

	res, err := c.http.Do(req)
	if err != nil {
		if !connected.Load() {
			return Result{Outcome: Rejected, Next: Retry, Error: shorten("bağlantı kurulamadı: " + err.Error())}
		}
		return Result{Outcome: Uncertain, Next: Retry, Error: shorten("cevap gelmedi: " + err.Error())}
	}
	defer func() { _ = res.Body.Close() }()
	// Gövde sonuna kadar okunur, yoksa bağlantı yeniden kullanılamaz.
	content, readErr := io.ReadAll(io.LimitReader(res.Body, maxBody))
	return interpret(res, content, readErr)
}

// interpret, Karar 6'daki tablodur.
func interpret(res *http.Response, content []byte, readErr error) Result {
	var answer struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Scope  string `json:"scope"`
	}
	parseErr := readErr
	if parseErr == nil {
		parseErr = json.Unmarshal(content, &answer)
	}
	code := res.StatusCode
	if code/100 == 2 && parseErr == nil && answer.Status == "accepted" {
		return Result{Outcome: Accepted, Next: Done, Status: code}
	}

	r := Result{Status: code, RetryAfter: shorten(res.Header.Get("Retry-After")), Error: http.StatusText(code)}
	if parseErr == nil && answer.Error != "" {
		r.Error = shorten(answer.Error)
	}
	r.Wait = retryAfter(r.RetryAfter, res.Header.Get("Date"), time.Now())

	switch {
	case code/100 == 2:
		r.Outcome, r.Next, r.Error = Uncertain, Retry, "başarılı cevap okunamadı"
	case code == http.StatusTooManyRequests && answer.Scope == "account":
		r.Outcome, r.Next = Rejected, PauseAccount
	case code == http.StatusTooManyRequests, code == http.StatusServiceUnavailable:
		r.Outcome, r.Next = Rejected, Retry
	case code/100 == 3, code == http.StatusUnauthorized, code == http.StatusForbidden,
		code == http.StatusNotFound, code == http.StatusMethodNotAllowed:
		r.Outcome, r.Next = Rejected, PauseSettings
	case code/100 == 4 && code != http.StatusRequestTimeout:
		r.Outcome, r.Next = Rejected, GiveUp
	default: // 408, kalan 5xx ve tanımadığımız her şey: almış olabilir
		r.Outcome, r.Next = Uncertain, Retry
	}
	return r
}

// retryAfter başlığı beklemeye çevirir. Yoksa, bozuksa veya geçmişteyse 0 döner. Çok büyük
// değer kısaltılmaz, yalnızca Go'nun sayabildiği en uzun süreye (292 yıl) sabitlenir.
//
// HTTP tarihi provider'ın saatiyle yazılmıştır; farkı kendi saatimizle değil, aynı cevabın
// Date başlığıyla alırız. Yoksa saatimiz ileriyse erken istek atardık.
func retryAfter(value, date string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || seconds > int64(math.MaxInt64/time.Second) {
			return math.MaxInt64
		}
		return time.Duration(seconds) * time.Second
	}
	until, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	if sent, err := http.ParseTime(date); err == nil {
		now = sent
	}
	return max(0, until.Sub(now)) // Sub taşmaz, sınırda kalır
}

// shorten, provider'dan gelen metni veritabanına yazılabilir hale getirir. Postgres bozuk
// UTF-8'i ve sıfır karakterini kabul etmez; sonuç o yüzden hiç yazılamazdı.
func shorten(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "?"), "\x00", "?")
	if r := []rune(s); len(r) > maxError {
		return fmt.Sprintf("%s…", string(r[:maxError]))
	}
	return s
}
