FROM golang:1.27-bookworm AS deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS test
# Kod değişince yeniden derlenmesin diye ağır parçalar ayrı katmanda hazırlanır.
RUN go build -race std github.com/jackc/pgx/v5/pgxpool github.com/anthropics/anthropic-sdk-go/v2 && go build -o /usr/local/bin/errcheck github.com/kisielk/errcheck
COPY cmd ./cmd
COPY internal ./internal
CMD ["sh", "-c", "go vet ./... && errcheck ./... && go test -race -count=1 -p 1 ./..."]

FROM deps AS build
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -o /out/ ./cmd/...

FROM alpine:3.23
RUN adduser -D -H app
COPY --from=build /out/ /app/
USER app
