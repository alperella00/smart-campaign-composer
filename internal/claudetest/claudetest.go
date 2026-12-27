// Package claudetest, testlerdeki sahte Claude'un akan cevabını yazar.
package claudetest

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Stream, düşünme parçasıyla başlayan bir akış yazar; metni size harflik parçalara böler.
// stop boşsa akış metinden sonra kapanışsız kalır, devamına test karar verir.
func Stream(w http.ResponseWriter, stop, text string, size int) {
	w.Header().Set("Content-Type", "text/event-stream")
	Event(w, "message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}`)
	Event(w, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`)
	Event(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"imza"}}`)
	Event(w, "content_block_stop", `{"type":"content_block_stop","index":0}`)
	Event(w, "content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`)
	for letters := []rune(text); len(letters) > 0; {
		n := min(size, len(letters))
		piece, _ := json.Marshal(string(letters[:n]))
		Event(w, "content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":`+string(piece)+`}}`)
		letters = letters[n:]
	}
	if stop == "" {
		return
	}
	Event(w, "content_block_stop", `{"type":"content_block_stop","index":1}`)
	Event(w, "message_delta", fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q,"stop_sequence":null},"usage":{"output_tokens":9}}`, stop))
	Event(w, "message_stop", `{"type":"message_stop"}`)
}

// Event tek olay yazar ve hemen yollar.
func Event(w http.ResponseWriter, name, data string) {
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
	_ = http.NewResponseController(w).Flush()
}
