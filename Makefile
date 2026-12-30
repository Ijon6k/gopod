.PHONY: help dev dev-backend dev-web build build-web build-backend deploy-lan test test-go test-web test-integration vm-test-debian vm-test-rhel check lint fmt vuln clean

GO ?= go
GO_PKGS := ./cmd/... ./internal/... ./pkg/... ./test/... ./web
BUN ?= bun
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo edge)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w \
	-X github.com/ijon6k/gopod/internal/updater.Version=$(VERSION) \
	-X github.com/ijon6k/gopod/internal/updater.BuildCommit=$(COMMIT) \
	-X github.com/ijon6k/gopod/internal/updater.BuildDate=$(BUILD_DATE)

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

dev-backend: ## Run Go backend locally on :8085
	PORT=8085 $(GO) run ./cmd/gopod

dev-web: ## Run SvelteKit dev server with HMR on :5173
	cd web && $(BUN) run dev

build-web: ## Build embedded SvelteKit SPA into web/dist
	cd web && $(BUN) install --frozen-lockfile && $(BUN) run build

build-backend: ## Build Go binary with embedded web assets
	CGO_ENABLED=0 $(GO) build -ldflags="$(LDFLAGS)" -o bin/gopod ./cmd/gopod

build: build-web build-backend ## Build web UI and Go single binary

deploy-lan: ## Fast local build & compressed LAN deploy to home server
	./scripts/deploy-lan.sh

test-go: ## Run Go unit tests with race detector
	$(GO) test -race $(GO_PKGS)

test-web: ## Run web unit tests
	cd web && $(BUN) test

test: test-go test-web ## Run all unit tests

test-integration: ## Run Go integration tests (requires rootless Podman)
	GOPOD_E2E=1 $(GO) test -v -race ./test/integration/...

vm-test-debian: ## Smoke-test GOPOD installer inside a disposable Debian Lima VM
	./test/vm/run-vm-test.sh debian

vm-test-rhel: ## Smoke-test GOPOD installer inside a disposable AlmaLinux (RHEL/SELinux) Lima VM
	./test/vm/run-vm-test.sh rhel

check: ## Run Go vet and SvelteKit type/template check
	$(GO) vet $(GO_PKGS)
	cd web && $(BUN) run check

lint: ## Run formatters, linters, and shell syntax checks
	@unformatted=$$(gofmt -l cmd internal pkg web test); \
	if [ -n "$$unformatted" ]; then echo "gofmt drift: $$unformatted"; exit 1; fi
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run ./...; else echo "golangci-lint not installed; skipping"; fi
	bash -n scripts/*.sh
	cd web && $(BUN) run lint

fmt: ## Format Go and web source files
	gofmt -w cmd internal pkg web test
	cd web && $(BUN) run format

vuln: ## Run govulncheck vulnerability scan
	@if command -v govulncheck >/dev/null 2>&1; then govulncheck ./...; else $(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...; fi

clean: ## Remove build artifacts and temporary files
	rm -rf bin tmp web/dist/* web/.svelte-kit
	touch web/dist/.gitkeep
