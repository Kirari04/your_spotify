.DEFAULT_GOAL := help

WEB := bun run --cwd web
DOCS := bun run --cwd docs
BUF := bun x @bufbuild/buf@1.76.0
AIR_VERSION := v1.67.5
AIR := .air/$(AIR_VERSION)/air
DEV_PORT ?= 8080
DEV_API_PORT ?= 8081
DATA_DIR ?= .local-data
PUBLIC_URL ?= http://127.0.0.1:$(DEV_PORT)
IMAGE ?= yourspotify:local

.PHONY: help install dev check lint test test-e2e web-build generate build up smoke docs-install docs docs-build

help: ## List available targets
	@awk 'BEGIN { FS = ":.*## " } /^[a-z-]+:.*## / { printf "  %-14s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

install: ## Install workspace dependencies
	bun install --frozen-lockfile

dev: web-build $(AIR) ## Run Air and Vite with live reload
	DEV_PORT="$(DEV_PORT)" DEV_API_PORT="$(DEV_API_PORT)" LISTEN_ADDR="127.0.0.1:$(DEV_API_PORT)" \
		DATA_DIR="$(DATA_DIR)" PUBLIC_URL="$(PUBLIC_URL)" AIR="./$(AIR)" bun run --parallel dev:api dev:web

$(AIR):
	GOBIN="$(CURDIR)/$(dir $@)" go install github.com/air-verse/air@$(AIR_VERSION)

check: lint test web-build test-e2e ## Run local Go, Vue, and Chromium checks

lint: install ## Run Go vet and check Vue linting and formatting
	go vet ./...
	$(WEB) lint

test: install ## Run Go and Vue tests
	go test -race -short ./...
	$(WEB) test

test-e2e: install ## Install Chromium and run browser tests
	$(WEB) playwright install --only-shell chromium
	$(WEB) test:e2e --workers=2

web-build: install ## Type-check and build the Vue app
	$(WEB) build

generate: ## Regenerate SQLite and RPC bindings
	go generate ./internal/storage
	$(BUF) lint
	$(BUF) generate

build: ## Build the Docker image
	docker build --tag "$(IMAGE)" .

up: build ## Build and start the Docker Compose deployment
	YOURSPOTIFY_IMAGE="$(IMAGE)" docker compose -f docker-compose-example.yml \
		$(if $(wildcard docker-compose-personal.yml),-f docker-compose-personal.yml) up --build --attach app

smoke: build ## Test fresh installation, migration, and restore in Docker
	bash scripts/smoke-rewrite.sh "$(IMAGE)"
	bash scripts/smoke-rewrite-mongo.sh "$(IMAGE)"

docs-install:
	bun install --cwd docs --frozen-lockfile

docs: docs-install ## Start the VitePress dev server
	$(DOCS) dev

docs-build: docs-install ## Build VitePress and check docs links
	$(DOCS) build
