.PHONY: test samples eval

# Önce ekran, sonra Go testleri: Vitest çalışırken Postgres açık olmaz. İlki düşse de
# ikincisi çalışır, biri düşerse komut hata döner.
test:
	@docker compose -f compose.test.yml run --rm --build web-test; web=$$?; \
	docker compose -f compose.test.yml run --rm --build go-test; go=$$?; \
	docker compose -f compose.test.yml down -v; \
	[ $$web -eq 0 ] || echo "Ekran testleri düştü"; [ $$go -eq 0 ] || echo "Go testleri düştü"; \
	[ $$web -eq 0 ] && [ $$go -eq 0 ]

# API bilerek değişince ekran testlerinin örnek cevaplarını yeniden yazar.
samples:
	@docker compose -f compose.test.yml run --rm --build -e UPDATE_SAMPLES=1 -v "$(CURDIR)/web/testdata:/src/web/testdata" \
		go-test go test -count=1 -run TestSamples ./internal/api; status=$$?; \
	docker compose -f compose.test.yml down -v; exit $$status

# 26 brief'i sorar, cevapları okunacak bir rapora yazar: docs/eval/. Key varsa Claude'a yaklaşık
# 65 istek gider; key'siz denemek için: ANTHROPIC_API_KEY= make eval
eval:
	@mkdir -p docs/eval
	@docker compose -f compose.test.yml run --rm --build eval; status=$$?; \
	docker compose -f compose.test.yml down -v; exit $$status
