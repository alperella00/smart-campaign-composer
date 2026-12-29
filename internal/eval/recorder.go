package eval

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// call, Claude'a giden tek istek ve gelen cevaptır. Tekrarlar ve düzelttirilen ilk cevap da
// ayrı birer call'dur. Başlıklar yazılmaz, çünkü API key oradadır.
type call struct {
	Brief        int             `json:"brief"`
	Step         string          `json:"step"` // "kitle", "sms" veya "email"
	Seconds      float64         `json:"seconds"`
	Status       int             `json:"status,omitempty"`
	RequestID    string          `json:"request_id,omitempty"` // Anthropic'in istek numarası
	InputTokens  int             `json:"input_tokens"`
	OutputTokens int             `json:"output_tokens"`
	Error        string          `json:"error,omitempty"` // cevap hiç gelmediyse veya yarıda kaldıysa
	Request      json.RawMessage `json:"request"`
	Response     any             `json:"response,omitempty"` // akan cevap, geldiği gibi düz yazıdır
}

// Recorder, Claude istemcisinin gönderdiği her isteği araya girip kaydeder. İstekler sırayla
// gittiği için kilit gerekmez.
type Recorder struct {
	Key string // cevabın içinde geçerse bile dosyaya yazılmaz

	out   io.Writer
	brief int
	step  string
	calls []call
	err   error // ilk yazma hatası
}

// Record, istemciye option.WithMiddleware ile verilir.
func (r *Recorder) Record(request *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	c := call{Brief: r.brief, Step: r.step, Request: body}
	start := time.Now()
	response, err := next(request)
	if err != nil {
		c.Error = err.Error()
		r.save(c, start)
		return response, err
	}
	c.Status, c.RequestID = response.StatusCode, response.Header.Get("request-id")
	response.Body = &copied{ReadCloser: response.Body, done: func(raw []byte, err error) {
		if c.Response = string(raw); json.Valid(raw) {
			c.Response = json.RawMessage(raw)
		}
		if err != nil {
			c.Error = err.Error()
		}
		c.InputTokens, c.OutputTokens = tokens(raw)
		r.save(c, start)
	}}
	return response, nil
}

func (r *Recorder) save(c call, start time.Time) {
	c.Seconds = time.Since(start).Seconds()
	r.calls = append(r.calls, c)
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(c)
	if err == nil {
		_, err = r.out.Write(r.hide(line.Bytes()))
	}
	if r.err == nil {
		r.err = err
	}
}

func (r *Recorder) hide(b []byte) []byte {
	if r.Key == "" {
		return b
	}
	return bytes.ReplaceAll(b, []byte(r.Key), []byte("[gizli]"))
}

// copied, istemcinin okuduğu cevabın bir kopyasını tutar; istemci cevabı kapatınca verir.
type copied struct {
	io.ReadCloser
	raw  []byte
	err  error
	done func(raw []byte, err error)
}

func (c *copied) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.raw = append(c.raw, p[:n]...)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

func (c *copied) Close() error {
	if c.done != nil {
		c.done(c.raw, c.err)
		c.done = nil
	}
	return c.ReadCloser.Close()
}

// tokens kullanımı cevaptan okur. Akan cevapta girdi ilk olayda, çıktının son hali sondaki
// olaydadır.
func tokens(raw []byte) (input, output int) {
	type usage struct {
		Input  int `json:"input_tokens"`
		Output int `json:"output_tokens"`
	}
	pieces := [][]byte{raw}
	if !json.Valid(raw) {
		pieces = bytes.Split(raw, []byte("\n"))
	}
	for _, piece := range pieces {
		var event struct {
			Usage   usage
			Message struct{ Usage usage }
		}
		if json.Unmarshal(bytes.TrimPrefix(piece, []byte("data: ")), &event) != nil {
			continue
		}
		input = max(input, event.Usage.Input, event.Message.Usage.Input)
		output = max(output, event.Usage.Output, event.Message.Usage.Output)
	}
	return input, output
}
