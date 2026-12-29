// eval, hazır brief'leri uygulamaya sorar ve cevapları okunacak bir rapora yazar.
// `make eval` ile çalışır.
package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/eval"
	"smart-campaign-composer/internal/llm"
	"smart-campaign-composer/internal/service"
)

func main() {
	service.Job("eval", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		dir, err := service.Env("EVAL_DIR")
		if err != nil {
			return err
		}
		cases, err := eval.Cases()
		if err != nil {
			return err
		}
		pool, err := database.Connect(ctx, url, backoff.Database)
		if err != nil {
			return err
		}
		defer pool.Close()

		recorder := &eval.Recorder{Key: strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))}
		model := llm.Open(recorder.Key, os.Getenv("ANTHROPIC_MODEL"), option.WithMiddleware(recorder.Record))
		slog.Info("eval başlıyor", "model", model.Name(), "brief", len(cases))
		turkey := time.FixedZone("TRT", 3*60*60)
		return eval.Write(ctx, pool, model, recorder, cases, dir, time.Now().In(turkey))
	})
}
