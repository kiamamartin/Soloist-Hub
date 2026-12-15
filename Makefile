SHELL := /bin/bash
export CGO_ENABLED := 0
export PATH := $(HOME)/go/bin:$(HOME)/.local/bin:$(PATH)

GO      ?= go
# Honour the go.mod toolchain pin even on machines whose local go env
# defaults GOTOOLCHAIN=local (go.mod requires go >= 1.27).
export GOTOOLCHAIN ?= auto
BUN     ?= bun
BIN     := bin/soloist-hub
VERSION ?= 0.0.0-dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build web-build test e2e lint sec dev fake-soloist deps-update tools clean

all: build

## build: web assets + static hub binary -> ./bin/soloist-hub
build: web-build
	mkdir -p bin
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/soloist-hub

web-build:
	$(BUN) install --frozen-lockfile --cwd web
	$(BUN) run --cwd web build

## test: Go race tests + web unit tests (race needs cgo; the shipped binary stays CGO_ENABLED=0)
test:
	CGO_ENABLED=1 $(GO) test -race ./...
	$(BUN) run --cwd web test

## e2e: Playwright against a fake Soloist (M4)
e2e:
	@echo "make e2e: not until M4 (fake Soloist lands in M1, Playwright in M4)" >&2
	@exit 1

## fake-soloist: start the fake Soloist WS for local work without Spotify (M1)
fake-soloist:
	$(GO) run ./cmd/fake-soloist --fixtures internal/upstream/fixtures

## dev: hub against local Soloist + vite dev server with proxy (needs M3 serve)
dev:
	@echo "make dev: not until M3 (soloist-hub serve)" >&2
	@exit 1

## lint: gofumpt, vet, staticcheck, golangci-lint, eslint, svelte-check, prettier
lint:
	@test -n "$$(command -v gofumpt)" || { echo "gofumpt missing — run: make tools"; exit 1; }
	gofumpt -l -d .
	$(GO) vet ./...
	staticcheck ./...
	golangci-lint run ./...
	$(BUN) run --cwd web lint
	$(BUN) run --cwd web check
	$(BUN) run --cwd web check:repo

## sec: govulncheck, gosec, osv-scanner, semgrep, gitleaks, bun audit
## (semgrep runs through uv or pipx; trivy is not wired up yet; Socket via GitHub app)
sec:
	@test -n "$$(command -v govulncheck)" || { echo "govulncheck missing — run: make tools"; exit 1; }
	@# govulncheck shells out to the `go` on PATH; put the toolchain-selected
	@# go (per go.mod) first so older system installs still load the module.
	PATH="$$($(GO) env GOROOT)/bin:$$PATH" govulncheck ./...
	gosec ./...
	osv-scanner scan source --config osv-scanner.toml -r .
	scripts/semgrep.sh
	gitleaks detect --no-banner --redact
	$(BUN) audit --cwd web --audit-level=high

## deps-update: bump everything to latest, then lint+test+sec (docs/dependencies_and_plugins.md §5)
deps-update:
	$(GO) get -u ./...
	$(GO) get toolchain@latest
	$(GO) mod tidy
	$(GO) mod verify
	$(BUN) update --cwd web --latest
	$(MAKE) lint test sec

## tools: install pinned dev tools from tools/versions.env
tools:
	bash scripts/install-tools.sh

clean:
	rm -rf bin web/dist/*
