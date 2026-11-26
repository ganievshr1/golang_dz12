FROM golang:1.26-alpine AS builder
WORKDIR /src/gateway

COPY --from=ledger_src /go.mod /go.sum ../ledger/
COPY go.mod go.sum ./
ARG GOPROXY
RUN go mod download

COPY --from=ledger_src / ../ledger/
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.23 AS runner
WORKDIR /app
COPY --from=builder /out/gateway ./gateway
USER nobody
EXPOSE 8080
STOPSIGNAL SIGINT
CMD ["./gateway"]