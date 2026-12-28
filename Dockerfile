FROM node:26-alpine AS web-deps
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund

FROM web-deps AS web
COPY web ./

# vue-tsc tipleri, Vitest davranışı kontrol eder; ikisi de çalışır, biri düşerse hata döner.
FROM web AS web-test
CMD ["sh", "-c", "npm run -s check; types=$?; npm run -s test && exit $types"]

FROM web AS web-build
RUN npm run build

FROM golang:1.27-bookworm AS deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS test
# Kod değişince yeniden derlenmesin diye ağır parçalar ayrı katmanda hazırlanır.
RUN go build -race std github.com/jackc/pgx/v5/pgxpool github.com/anthropics/anthropic-sdk-go/v2 && go build -o /usr/local/bin/errcheck github.com/kisielk/errcheck
COPY cmd ./cmd
COPY internal ./internal
# Ekran testlerinin örnek cevapları, API'nin bugünkü cevabıyla karşılaştırılır.
COPY web/testdata ./web/testdata
CMD ["sh", "-c", "go vet ./... && errcheck ./... && go test -race -count=1 -p 1 ./..."]

FROM deps AS build
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -o /out/ ./cmd/...

FROM alpine:3.23
RUN adduser -D -H app
COPY --from=build /out/ /app/
COPY --from=web-build /web/dist /app/web
USER app
