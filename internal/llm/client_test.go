package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/llm"
)

// step, sahte Claude'un bir isteğe verdiği cevaptır.
type step func(w http.ResponseWriter, r *http.Request)

func says(stop, text string) step {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":%q,
			"content":[{"type":"thinking","thinking":"","signature":"imza"},{"type":"text","text":%q}],"usage":{"input_tokens":1,"output_tokens":1}}`, stop, text)
	}
}

func fails(status int, headers ...string) step {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"olmadı"}}`)
	}
}

func drops(http.ResponseWriter, *http.Request)     { panic(http.ErrAbortHandler) }
func hangs(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

type fakeClaude struct {
	mu     sync.Mutex
	bodies []string
	times  []time.Time
	key    string
	client *llm.Client
}

var quick = llm.Limits{Request: 300 * time.Millisecond, Total: 5 * time.Second,
	Retry: backoff.Policy{Base: 5 * time.Millisecond, Max: 10 * time.Millisecond}}

// claude, adımları sırayla oynatır; son adım tekrar eder.
func claude(t *testing.T, limits llm.Limits, steps ...step) *fakeClaude {
	t.Helper()
	f := &fakeClaude{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		n := len(f.bodies)
		f.bodies, f.times = append(f.bodies, string(body)), append(f.times, time.Now())
		f.key = r.Header.Get("Authorization") + r.Header.Get("X-Api-Key")
		f.mu.Unlock()
		steps[min(n, len(steps)-1)](w, r)
	}))
	t.Cleanup(server.Close)
	f.client = llm.New("gizli-key", "claude-haiku-5-5", limits, option.WithBaseURL(server.URL))
	return f
}

func (f *fakeClaude) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bodies...)
}

func TestHowManyRequestsAreSent(t *testing.T) {
	ok, bad := says("end_turn", good), says("end_turn", "bozuk")
	for name, c := range map[string]struct {
		steps []step
		want  int
		fails llm.Problem // boşsa kural gelir
	}{
		"ilk seferde":                 {[]step{ok}, 1, ""},
		"429 ve 500 sonra":            {[]step{fails(429), fails(500), ok}, 3, ""},
		"529 hiç geçmez":              {[]step{fails(529)}, 3, llm.Unavailable},
		"bağlantı kopar":              {[]step{drops, ok}, 2, ""},
		"bağlantı hep kopar":          {[]step{drops}, 3, llm.Unavailable},
		"zaman aşımı":                 {[]step{hangs, ok}, 2, ""},
		"400":                         {[]step{fails(400), ok}, 1, llm.BadRequest},
		"401":                         {[]step{fails(401), ok}, 1, llm.Unauthorized},
		"düzeltme":                    {[]step{bad, ok}, 2, ""},
		"düzelmez":                    {[]step{bad}, 2, llm.Invalid},
		"şemaya uymaz, sonra uyar":    {[]step{says("schema_enforcement_failed", ""), ok}, 2, ""},
		"şemaya hiç uymaz":            {[]step{says("schema_enforcement_failed", "")}, 2, llm.Unenforced},
		"tek hak ikisine birden":      {[]step{says("schema_enforcement_failed", ""), bad, ok}, 2, llm.Invalid},
		"ret":                         {[]step{says("refusal", good), ok}, 1, llm.Refused},
		"token sınırı":                {[]step{says("max_tokens", good), ok}, 1, llm.CutOff},
		"düzeltmenin tekrarları ayrı": {[]step{fails(500), fails(500), bad, fails(500), fails(500), ok}, 6, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := claude(t, quick, c.steps...)
			got, err := f.client.Audience(t.Context(), "İstanbul")
			var failure *llm.Failure
			if errors.As(err, &failure); c.fails == "" && err != nil || c.fails != "" && (failure == nil || failure.Problem != c.fails) {
				t.Fatalf("hata %v, beklenen %q", err, c.fails)
			}
			if _, err := json.Marshal(got.Rule); (err == nil) != (c.fails == "") {
				t.Fatalf("kural geldi mi: %v", err == nil)
			}
			if n := len(f.requests()); n != c.want {
				t.Fatalf("%d istek gitti, beklenen %d", n, c.want)
			}
			if !strings.Contains(f.key, "gizli-key") || err != nil && strings.Contains(err.Error(), "gizli-key") {
				t.Fatalf("key istekte yok veya hatada görünüyor: %v", err)
			}
		})
	}
}

func TestCorrectionShowsTheProblem(t *testing.T) {
	wrong := strings.Replace(good, "istanbul", "Atlantis", 1)
	f := claude(t, quick, says("end_turn", wrong), says("end_turn", good))
	if _, err := f.client.Audience(t.Context(), "Atlantis'tekiler"); err != nil {
		t.Fatal(err)
	}
	var first, second struct {
		System   json.RawMessage   `json:"system"`
		Messages []json.RawMessage `json:"messages"`
	}
	bodies := f.requests()
	if err := errors.Join(json.Unmarshal([]byte(bodies[0]), &first), json.Unmarshal([]byte(bodies[1]), &second)); err != nil {
		t.Fatal(err)
	}
	if string(first.System) != string(second.System) || len(second.Messages) != 3 || string(first.Messages[0]) != string(second.Messages[0]) {
		t.Fatalf("ilk istek değişti:\n%s\n%s", bodies[0], bodies[1])
	}
	// Claude kendi cevabını, düşünme imzasıyla birlikte değişmeden görür.
	if own := string(second.Messages[1]); !strings.Contains(own, `"assistant"`) || !strings.Contains(own, "Atlantis") || !strings.Contains(own, "imza") {
		t.Fatalf("önceki cevap: %s", own)
	}
	if fix := string(second.Messages[2]); !strings.Contains(fix, `"user"`) || !strings.Contains(fix, "problem") || !strings.Contains(fix, "bilinmeyen şehir") {
		t.Fatalf("düzeltme isteği: %s", fix)
	}

	f = claude(t, quick, says("schema_enforcement_failed", "yarım"), says("end_turn", good))
	if _, err := f.client.Audience(t.Context(), "İstanbul"); err != nil {
		t.Fatal(err)
	}
	if bodies := f.requests(); bodies[0] != bodies[1] {
		t.Fatalf("aynı istek gitmeliydi:\n%s\n%s", bodies[0], bodies[1])
	}
}

func TestRetryAfterIsRespected(t *testing.T) {
	f := claude(t, quick, fails(429, "Retry-After", "1"), says("end_turn", good))
	if _, err := f.client.Audience(t.Context(), "İstanbul"); err != nil {
		t.Fatal(err)
	}
	if gap := f.times[1].Sub(f.times[0]); gap < time.Second {
		t.Fatalf("Retry-After 1 saniyeydi, istek %s sonra gitti", gap)
	}

	// Kalan süreye sığmayan bekleme hiç başlamaz.
	f = claude(t, quick, fails(429, "Retry-After", "60"), says("end_turn", good))
	start := time.Now()
	_, err := f.client.Audience(t.Context(), "İstanbul")
	var failure *llm.Failure
	if took := time.Since(start); !errors.As(err, &failure) || failure.Problem != llm.Unavailable || len(f.requests()) != 1 || took > time.Second {
		t.Fatalf("hata %v, %d istek, %s", err, len(f.requests()), took)
	}
}

func TestTotalTimeAndCancel(t *testing.T) {
	limits := quick
	limits.Request, limits.Total = 200*time.Millisecond, 300*time.Millisecond
	f := claude(t, limits, hangs)
	start := time.Now()
	_, err := f.client.Audience(t.Context(), "İstanbul")
	var failure *llm.Failure
	if took := time.Since(start); !errors.As(err, &failure) || failure.Problem != llm.Unavailable || took > time.Second || len(f.requests()) != 2 {
		t.Fatalf("toplam süre: hata %v, %s, %d istek", err, took, len(f.requests()))
	}

	// Tarayıcı kapandı: tekrar denenmez, Claude'a giden istek de iptal olur.
	stopped := make(chan struct{})
	limits.Request, limits.Total = 5*time.Second, 5*time.Second
	ctx, cancel := context.WithCancel(t.Context())
	f = claude(t, limits, func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
		close(stopped)
	})
	// Vazgeçmek Claude'un arızası değildir; *Failure dönseydi ekrana "ulaşılamadı" yazılırdı.
	failure = nil
	if _, err := f.client.Audience(ctx, "İstanbul"); !errors.Is(err, context.Canceled) || errors.As(err, &failure) {
		t.Fatalf("vazgeçince: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Claude'a giden istek iptal edilmedi")
	}
	if n := len(f.requests()); n != 1 {
		t.Fatalf("vazgeçince %d istek gitti", n)
	}
}

// Go'nun HTTP istemcisi, daha önce kullanılmış bağlantı koparsa isteği kendisi de tekrar
// gönderebilir. Öyle olsaydı burada 1 + 3 yerine daha çok istek görülürdü.
func TestNoHiddenRetryOnReusedConnection(t *testing.T) {
	f := claude(t, quick, says("end_turn", good), drops)
	if _, err := f.client.Audience(t.Context(), "İstanbul"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.Audience(t.Context(), "İstanbul"); err == nil {
		t.Fatal("kopan bağlantıdan cevap geldi")
	}
	if n := len(f.requests()); n != 4 {
		t.Fatalf("%d istek gitti, beklenen 4", n)
	}
}

// Key varken Claude, yokken mock. Yalnızca boşluk da "yok" demektir.
func TestOpenPicksTheModel(t *testing.T) {
	for _, c := range []struct{ key, model, want string }{
		{"", "claude-haiku-5-5", "mock"},
		{" \n", "", "mock"},
		{"gizli-key", "", "claude-haiku-5-5"},
		{"gizli-key", "claude-sonnet-5-6", "claude-sonnet-5-6"},
	} {
		if got := llm.Open(c.key, c.model).Name(); got != c.want {
			t.Errorf("key %q, model %q: %s, beklenen %s", c.key, c.model, got, c.want)
		}
	}
}
