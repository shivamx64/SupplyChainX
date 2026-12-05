SHELL := /bin/bash
GO ?= go
BACKEND := backend
VERSION ?= dev

.PHONY: help build test test-integration vet fmt check api worker migrate compose-up compose-down compose-logs openapi-lint clean

help:
	@echo "SupplyChainX Phase 1 targets"
	@echo "  make build             Build all Go binaries"
	@echo "  make test              Run all Go tests"
	@echo "  make test-integration  Run integration tests against SCX_TEST_DATABASE_URL"
	@echo "  make vet               Run go vet"
	@echo "  make fmt               Format Go code"
	@echo "  make check             fmt check + vet + tests"
	@echo "  make api               Run the API locally"
	@echo "  make worker            Run the worker locally"
	@echo "  make migrate           Apply database migrations"
	@echo "  make compose-up        Start the full local stack"
	@echo "  make compose-down      Stop the full local stack"
	@echo "  make openapi-lint      Lint docs/openapi.yaml with Redocly"
	@echo "  make clean             Remove local build and runtime artifacts"

build:
	cd $(BACKEND) && $(GO) build ./...

test:
	cd $(BACKEND) && $(GO) test ./...

test-integration:
	cd $(BACKEND) && $(GO) test ./tests -count=1

vet:
	cd $(BACKEND) && $(GO) vet ./...

fmt:
	cd $(BACKEND) && gofmt -w .

check:
	@test -z "$$(cd $(BACKEND) && gofmt -l .)" || (echo "gofmt required"; cd $(BACKEND) && gofmt -l .; exit 1)
	cd $(BACKEND) && $(GO) vet ./...
	cd $(BACKEND) && $(GO) test ./...

api:
	cd $(BACKEND) && $(GO) run ./cmd/api

worker:
	cd $(BACKEND) && $(GO) run ./cmd/worker

migrate:
	cd $(BACKEND) && $(GO) run ./cmd/migrate

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down

compose-logs:
	docker compose logs -f api worker

openapi-lint:
	npx --yes @redocly/cli@latest lint docs/openapi.yaml

clean:
	rm -rf $(BACKEND)/var $(BACKEND)/coverage.out
