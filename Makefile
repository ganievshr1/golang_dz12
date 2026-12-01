.DEFAULT_GOAL := build

GO ?= go
GOOSE ?= goose
PROTOC ?= protoc
COMPOSE ?= docker compose
MANAGE_DB ?= 1

PROTO := proto/ledger/v1/ledger.proto
GW_PROTO := Mledger/v1/ledger.proto=example.com/finance-services/gateway/ledger/v1;ledgerv1

.PHONY: build test migrate-up migrate-down compose-up compose-down logs proto

build:
	mkdir -p bin
	$(GO) -C ledger build -o ../bin/ledger ./cmd/ledger
	$(GO) -C gateway build -o ../bin/gateway .

test:
	$(GO) -C ledger test ./...
	$(GO) -C gateway test ./...

migrate-up migrate-down:
	@if [ "$(MANAGE_DB)" = 1 ]; then $(COMPOSE) up -d --wait db; fi
	@set -e; if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
	: "$${DATABASE_URL:?Set DATABASE_URL or copy .env.example to .env}"; \
	$(GOOSE) -dir ./ledger/migrations postgres "$$DATABASE_URL" $(patsubst migrate-%,%,$@)

compose-up: migrate-up
	$(COMPOSE) up -d --build --wait

compose-down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f gateway ledger db

proto:
	$(PROTOC) -I ./proto --go_out=./ledger --go_opt=paths=source_relative \
		--go-grpc_out=./ledger --go-grpc_opt=paths=source_relative $(PROTO)
	$(PROTOC) -I ./proto --go_out=./gateway --go_opt=paths=source_relative --go_opt='$(GW_PROTO)' \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative --go-grpc_opt='$(GW_PROTO)' $(PROTO)