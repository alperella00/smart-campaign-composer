.PHONY: test

test:
	@docker compose -f compose.test.yml run --rm --build go-test; status=$$?; \
	docker compose -f compose.test.yml down -v; exit $$status
