package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"smart-campaign-composer/internal/audience"
)

// Answer, Claude'un veya mock'un ham cevabıdır. İkisi de aynı kontrolden geçer.
type Answer struct {
	Stop string // cevabın neden bittiği (stop_reason)
	Text string
}

func answerOf(m *anthropic.Message) Answer {
	a := Answer{Stop: string(m.StopReason)}
	for _, block := range m.Content {
		// Başta düşünme parçası gelebilir; yalnızca metin okunur.
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			a.Text += text.Text
		}
	}
	return a
}

// Problem, kullanılamayan cevabın türüdür; sonraki adımı belirler.
type Problem string

const (
	Invalid    Problem = "invalid"    // tamamlandı ama kurala uymuyor: hata gösterilip bir kez düzelttirilir
	Unenforced Problem = "unenforced" // şemaya uyamadı: atılır, aynı istek bir kez yeniden gider
	Refused    Problem = "refused"    // Claude reddetti: tekrar istek gitmez
	CutOff     Problem = "cut_off"    // token sınırında kesildi: tekrar istek gitmez
	Unexpected Problem = "unexpected" // tanınmayan bitiş: tekrar istek gitmez

	// Bunlarda cevap hiç gelmemiştir.
	Unavailable  Problem = "unavailable"  // tekrarlara rağmen ulaşılamadı veya süre doldu
	Unauthorized Problem = "unauthorized" // key yanlış veya yetkisiz
	Interrupted  Problem = "interrupted"  // metin ekrana akarken koptu: tekrar istek gitmez
	MockLimit    Problem = "mock_limit"   // bunu yalnızca gerçek Claude yapabilir
	BadRequest   Problem = "bad_request"  // istek kabul edilmedi, tekrar aynı sonucu verir
)

// Failure, cevabın neden kullanılamadığıdır. Detail, Invalid ise Claude'a da gösterilir.
type Failure struct {
	Problem Problem
	Detail  string
	Cause   error // yalnızca log için; ekrana yazılmaz
}

func (f *Failure) Unwrap() error { return f.Cause }

func (f *Failure) Error() string {
	return fmt.Sprintf("Claude'un cevabı kullanılamadı (%s): %s", f.Problem, f.Detail)
}

func invalid(format string, args ...any) *Failure {
	return &Failure{Problem: Invalid, Detail: fmt.Sprintf(format, args...)}
}

// finished, JSON'a bakmadan önce cevabın normal bittiğini kontrol eder. Yarım kalan veya
// reddedilen cevabın içinde geçerli görünen bir JSON olabilir; o kullanılmaz.
func (a Answer) finished() error {
	switch anthropic.StopReason(a.Stop) {
	case anthropic.StopReasonEndTurn:
		return nil
	case anthropic.StopReasonSchemaEnforcementFailed:
		return &Failure{Problem: Unenforced, Detail: "cevap şemaya uydurulamadı"}
	case anthropic.StopReasonRefusal:
		return &Failure{Problem: Refused, Detail: "Claude bu isteği yanıtlamadı"}
	case anthropic.StopReasonMaxTokens:
		return &Failure{Problem: CutOff, Detail: "cevap uzunluk sınırında kesildi"}
	default:
		return &Failure{Problem: Unexpected, Detail: fmt.Sprintf("beklenmeyen bitiş nedeni %q", a.Stop)}
	}
}

// Audience, brief'ten çıkan sonuçtur: ya doğrulanmış kural ya pazarlamacıya sorulacak soru.
type Audience struct {
	Rule     audience.Rule
	Question string // doluysa kural yoktur
	Notice   string // kuralın üstünde gösterilecek uyarı; yalnızca mock doldurur
}

// ReadAudience kitle cevabını okur. Hata her zaman *Failure'dır.
func ReadAudience(a Answer) (Audience, error) {
	if err := a.finished(); err != nil {
		return Audience{}, err
	}
	var input struct {
		Status     string          `json:"status"`
		Question   *string         `json:"question"`
		Audience   *string         `json:"audience"`
		Conditions json.RawMessage `json:"conditions"`
	}
	decoder := json.NewDecoder(strings.NewReader(a.Text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return Audience{}, invalid("JSON okunamadı: %v", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Audience{}, invalid("JSON'dan sonra fazladan metin var")
	}

	switch strings.ToLower(input.Status) {
	case "ok":
	case "needs_clarification", "unsupported":
		// Koşullar dolu gelse de okunmaz; Claude emin olmadığını söylüyor.
		return Audience{Question: question(input.Question)}, nil
	default:
		return Audience{}, invalid("status %q, ok, needs_clarification veya unsupported olmalı", input.Status)
	}

	if len(bytes.TrimSpace(input.Conditions)) == 0 {
		return Audience{}, invalid("conditions eksik")
	}
	raw, err := json.Marshal(map[string]any{"audience": input.Audience, "conditions": input.Conditions})
	if err != nil {
		return Audience{}, invalid("%v", err)
	}
	rule, err := audience.Parse(raw)
	if err != nil {
		return Audience{}, invalid("%v", err)
	}
	return Audience{Rule: rule}, nil
}

// question boş gelirse genel bir soru koyar; eksik soru için düzeltme hakkı harcanmaz.
func question(q *string) string {
	if q == nil || strings.TrimSpace(*q) == "" {
		return "Brief'ten kitle çıkarılamadı. Kime gönderileceğini daha açık yazın, örneğin \"İstanbul'da son 30 günde alışveriş yapanlar\"."
	}
	return strings.TrimSpace(*q)
}
