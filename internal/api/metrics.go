package api

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

const metricsTimeout = 5 * time.Second

// metric, veritabanından okunan bir ölçümdür. Sorgu önce etiketlerin değerini, en sonda
// sayıyı döner. Hiç mesajı olmayan kanal ve durum da 0 olarak yazılır.
type metric struct {
	name, kind, help string
	labels           []string
	sql              string
}

// "_total" sayaçları hiç azalmamalıdır, azalan sayacı Prometheus yeniden başlamış sanır. Bu
// yüzden yalnızca sonucu yazılmış denemeler sayılır: açık deneme satırı silinebilir
// (queue.cancelAttempt), sonucu yazılmış olan hiç silinmez.
var metrics = []metric{
	{"composer_messages", "gauge", "Kanal ve duruma göre mesaj sayısı.", []string{"channel", "status"}, `
		SELECT c.name, s.status, count(m.id)::float8
		FROM channels c
		CROSS JOIN unnest('` + campaign.MessageStatuses + `'::text[]) AS s (status)
		LEFT JOIN messages m ON m.channel = c.name AND m.status = s.status
		GROUP BY 1, 2 ORDER BY 1, 2`},
	{"composer_send_attempts_total", "counter", "Biten gönderim denemeleri, provider'ın cevap koduna göre. Cevap gelmediyse none.", []string{"channel", "code"}, `
		SELECT channel, code, sum(n)::float8 FROM (
			SELECT m.channel, coalesce(a.http_status::text, 'none') AS code, 1 AS n
			FROM message_attempts a JOIN messages m ON m.id = a.message_id WHERE a.outcome IS NOT NULL
			UNION ALL SELECT name, '429', 0 FROM channels) AS x
		GROUP BY 1, 2 ORDER BY 1, 2`},
	// Mesajın ilk biten denemesinden sonrakiler. "Önünde başka satır var mı" diye sorulsaydı,
	// öndeki açık satır silinince sayaç geri giderdi.
	{"composer_send_retries_total", "counter", "Biten denemelerden tekrar olanlar.", []string{"channel"}, `
		SELECT c.name, (count(a.message_id) - count(DISTINCT a.message_id))::float8
		FROM channels c
		LEFT JOIN messages m ON m.channel = c.name
		LEFT JOIN message_attempts a ON a.message_id = m.id AND a.outcome IS NOT NULL
		GROUP BY 1 ORDER BY 1`},
	// Hız sınırı sonuca bakmaz: 429 alan ve cevabı beklenen istekler de sayılır.
	{"composer_send_requests_per_second", "gauge", "Son 10 saniyede atılan bütün isteklerin saniyelik ortalaması.", []string{"channel"}, `
		SELECT c.name, count(a.message_id)::float8 / 10
		FROM channels c
		LEFT JOIN messages m ON m.channel = c.name
		LEFT JOIN message_attempts a ON a.message_id = m.id AND a.started_at > now() - interval '10 seconds'
		GROUP BY 1 ORDER BY 1`},
	{"composer_queue_oldest_age_seconds", "gauge", "Kuyrukta bekleyen (queued, retry_wait) en eski mesajın yaşı. Bekleyen yoksa 0.", []string{"channel"}, `
		SELECT c.name, greatest(0, coalesce(extract(epoch FROM now() - min(m.created_at)), 0))::float8
		FROM channels c LEFT JOIN messages m ON m.channel = c.name AND m.status IN ('queued', 'retry_wait')
		GROUP BY 1 ORDER BY 1`},
	{"composer_channel_paused_until_timestamp_seconds", "gauge", "Kanal duraklatıldıysa bitiş zamanı (Unix saniyesi). Duraklatılmadıysa 0.", []string{"channel"}, `
		SELECT name, CASE WHEN paused_until > now() THEN extract(epoch FROM paused_until) ELSE 0 END::float8
		FROM channels ORDER BY 1`},
}

// metrics sistemin sayılarını Prometheus'un metin biçiminde verir. Veritabanı okunamazsa
// 503 döner: 0 yazmak "kuyruk boş" demek olurdu.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), metricsTimeout)
	defer cancel()
	var out bytes.Buffer
	// Sorgular aynı anın görüntüsünü okur; yoksa arada biten mesaj iki durumda birden sayılabilirdi.
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for _, m := range metrics {
			if err := m.write(ctx, tx, &out); err != nil {
				return fmt.Errorf("%s: %w", m.name, err)
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("metrics okunamadı", "hata", err)
		http.Error(w, "veritabanına ulaşılamıyor", http.StatusServiceUnavailable)
		return
	}
	writeClaude(&out, s.LLM.Stats())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if _, err := w.Write(out.Bytes()); err != nil {
		slog.Debug("cevap yazılamadı", "hata", err)
	}
}

func (m metric) write(ctx context.Context, tx pgx.Tx, out *bytes.Buffer) error {
	writeHeader(out, m.name, m.kind, m.help)
	rows, err := tx.Query(ctx, m.sql)
	if err != nil {
		return err
	}
	values, number := make([]string, len(m.labels)), 0.0
	targets := []any{}
	for i := range values {
		targets = append(targets, &values[i])
	}
	_, err = pgx.ForEachRow(rows, append(targets, &number), func() error {
		labels := make([]string, len(values))
		for i, value := range values {
			labels[i] = m.labels[i] + `="` + value + `"`
		}
		writeLine(out, m.name, strings.Join(labels, ","), number)
		return nil
	})
	return err
}

// writeClaude: süre "summary" türündedir. Ortalama, _sum / _count ile bulunur.
func writeClaude(out *bytes.Buffer, stats []llm.Stat) {
	const name = "composer_llm_duration_seconds"
	writeHeader(out, name, "summary", "Claude işlerinin sayısı ve toplam süresi. Bir iş, bir kitle veya bir kanal metnidir.")
	for _, stat := range stats {
		label := `status="` + stat.Status + `"`
		writeLine(out, name+"_sum", label, stat.Seconds)
		writeLine(out, name+"_count", label, float64(stat.Count))
	}
}

func writeHeader(out *bytes.Buffer, name, kind, help string) {
	fmt.Fprintf(out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
}

// writeLine: etiket değerleri hep bizim sabitlerimiz ve HTTP kodlarıdır, kaçış gerekmez.
func writeLine(out *bytes.Buffer, name, labels string, value float64) {
	fmt.Fprintf(out, "%s{%s} %s\n", name, labels, strconv.FormatFloat(value, 'f', -1, 64))
}
