FROM golang:1.26-alpine AS builder
WORKDIR /src/ledger

COPY go.mod go.sum ./
ARG GOPROXY
RUN go mod download

COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.23 AS runner
WORKDIR /app

COPY --from=builder /out/ledger ./ledger

USER nobody
EXPOSE 50051
STOPSIGNAL SIGINT

CMD ["./ledger"]