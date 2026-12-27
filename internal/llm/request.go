// Package llm, Claude'a giden istekleri kurar (Karar 5). Talimat, sözlük ve şema ayrı
// dosyalardadır; Go bilmeyen de okuyup değiştirebilir.
package llm

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

var (
	//go:embed kitle.md
	audienceRules string
	//go:embed sozluk.md
	glossary string
	//go:embed kitle.schema.json
	audienceSchema []byte
)

// Claude'un düşünmesi de bu sınırdan sayılır; dar tutulursa cevap yarıda kesilir.
const maxTokens = 16000

// AudienceRequest, brief'ten kitle kuralını isteyen isteği kurar. Brief güvenilmeyen
// veridir: talimata karışmaz, kullanıcı mesajında kendi JSON alanında durur.
func AudienceRequest(model, brief string) (anthropic.MessageNewParams, error) {
	return request(model, audienceRules+"\n"+glossary, audienceSchema, struct {
		Brief string `json:"brief"`
	}{brief})
}

func request(model, system string, rawSchema []byte, input any) (anthropic.MessageNewParams, error) {
	var user bytes.Buffer
	encoder := json.NewEncoder(&user)
	encoder.SetEscapeHTML(false) // "<" olduğu gibi kalsın; tırnak ve satır sonu yine kaçışlıdır
	if err := encoder.Encode(input); err != nil {
		return anthropic.MessageNewParams{}, err
	}

	// Claude alanları şemadaki sırayla yazar: status, koşullardan önce gelmelidir. Go map'i
	// alfabetik yazdığı için içerisi RawMessage olarak, dosyadaki sırasıyla taşınır.
	var parts map[string]json.RawMessage
	if err := json.Unmarshal(rawSchema, &parts); err != nil {
		return anthropic.MessageNewParams{}, fmt.Errorf("şema okunamadı: %w", err)
	}
	schema := make(map[string]any, len(parts))
	for key, part := range parts {
		schema[key] = part
	}

	return anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user.String()))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortMedium, // varsayılanı modele göre değişir, açıkça yazılır
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	}, nil
}
