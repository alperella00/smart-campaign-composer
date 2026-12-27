package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

type generateRequest struct {
	Version int    `json:"version"` // pazarlamacının gördüğü sürüm
	Channel string `json:"channel"` // "sms" veya "email"
	// Request "Ne değişsin?" isteğidir. Yoksa metin baştan yazılır.
	Request *string `json:"request"`
}

// generated, "done" olayının verisidir: kaydedilmiş kampanya ve yeni sürümü.
type generated struct {
	campaign.Edited
	LLM string `json:"llm"`
}

// generate tek kanalın metnini ürettirir ve yazılırken tarayıcıya akıtır. Üretim başlamadan
// gelen ret normal bir JSON cevabıdır; başladıktan sonrası olay olarak gider:
//
//	text     {"field":"sms_body","text":"..."}  önizlemeye eklenecek parça
//	restart  {}                                 önizlemeyi sil, metin baştan yazılıyor
//	done     kampanya                           metin kaydedildi, yeni sürüm içinde
//	error    {"code":"...","error":"..."}       hiçbir şey kaydedilmedi
func (s *Server) generate(w http.ResponseWriter, r *http.Request) {
	id, request, ok := read[generateRequest](w, r)
	if !ok {
		return
	}
	ctx, cancel := s.generation(r.Context())
	defer cancel()

	var stream *eventStream
	c, err := s.writeText(ctx, id, request, func() *eventStream {
		stream = openStream(w)
		return stream
	})
	// Buraya gelindiğinde kilit açılmıştır; tarayıcı hatayı görür görmez yeniden isteyebilir.
	switch {
	case err == nil:
		stream.send("done", generated{Edited: c.Checked(), LLM: s.LLM.Name()})
	case stream == nil:
		fail(w, err)
	default:
		_, rejection := describe(err, textAdvice)
		var failure *llm.Failure
		if errors.As(err, &failure) && failure.Problem == llm.Invalid {
			rejection.Problems = strings.Split(failure.Detail, "\n")
		}
		stream.send("error", rejection)
	}
}

// writeText kilidi alır, metni yazdırır ve kontrolden geçerse kaydeder. open, artık ret
// gelmeyeceği belli olunca akışı başlatır.
func (s *Server) writeText(ctx context.Context, id int64, r generateRequest, open func() *eventStream) (campaign.Campaign, error) {
	if r.Request != nil {
		if err := campaign.CheckRequest(*r.Request); err != nil {
			return campaign.Campaign{}, err
		}
	}
	g, err := campaign.StartGeneration(ctx, s.DB, id, r.Version)
	if err != nil {
		return campaign.Campaign{}, err
	}
	defer release(ctx, g)
	saved, err := g.Saved(r.Channel, r.Request != nil)
	if err != nil {
		return campaign.Campaign{}, err
	}

	job := llm.Job{Channel: r.Channel, Brief: g.Campaign.Brief, Rule: g.Campaign.Rule}
	var sources []string // brief'ten başka, oran ve linkin geçebileceği yerler
	if r.Request != nil {
		job.Current, job.Request = &saved, *r.Request
		sources = saved.Parts(*r.Request)
	}
	stream := open()
	text, err := s.LLM.Write(ctx, job, llm.Output{
		Show:    func(field, text string) { stream.send("text", map[string]string{"field": field, "text": text}) },
		Restart: func() { stream.send("restart", struct{}{}) },
		Check: func(t campaign.Text) ([]string, error) {
			now, err := s.Now(ctx)
			if err != nil {
				return nil, err
			}
			return g.Check(ctx, now, t, sources...)
		},
	})
	if err != nil {
		return campaign.Campaign{}, err
	}
	return g.SaveText(ctx, text)
}

var textAdvice = map[llm.Problem]string{
	llm.Refused:     "Claude bu metni yazmadı. Brief'i değiştirin veya metni elle yazın",
	llm.Invalid:     "Claude'un metni kontrolden geçmedi ve kaydedilmedi. Yeniden üretin veya elle yazın",
	llm.CutOff:      "Metin yarıda kaldı ve kaydedilmedi. Yeniden üretebilirsiniz",
	llm.Interrupted: "Metin yarıda kaldı ve kaydedilmedi. Yeniden üretebilirsiniz",
}

// eventStream, açık tutulan cevaba SSE biçiminde olay yazar.
type eventStream struct {
	w     http.ResponseWriter
	flush func() error
}

func openStream(w http.ResponseWriter) *eventStream {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	e := &eventStream{w: w, flush: http.NewResponseController(w).Flush}
	e.check(e.flush()) // tarayıcı ilk kelimeden önce üretimin başladığını görür
	return e
}

func (e *eventStream) send(name string, data any) {
	raw, err := json.Marshal(data) // JSON tek satırdır, olayın sınırını bozamaz
	if err == nil {
		_, err = fmt.Fprintf(e.w, "event: %s\ndata: %s\n\n", name, raw)
	}
	if err == nil {
		err = e.flush()
	}
	e.check(err)
}

// check: tarayıcı gittiyse isteğin ctx'i zaten iptal olur, burada yalnızca not düşülür.
func (e *eventStream) check(err error) {
	if err != nil {
		slog.Debug("olay yazılamadı", "hata", err)
	}
}
