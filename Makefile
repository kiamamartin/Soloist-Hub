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

.PHONY: all build dist sbom web-build test e2e lint sec dev fake-soloist deps-update tools clean

all: build

## build: web assets + static hub binary -> ./bin/soloist-hub
build: web-build
	mkdir -p bin
	$(GO) build -trimpath -buildvcs=false -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/soloist-hub

## dist: reproducible release tarball in dist/ (make dist VERSION=1.0.0)
DIST := soloist-hub-$(VERSION)-linux-amd64
dist: export GOOS := linux
dist: export GOARCH := amd64
dist: export GOAMD64 := v1
dist: build
	rm -rf dist
	mkdir -p dist/$(DIST)/deploy dist/$(DIST)/scripts
	cp $(BIN) LICENSE README.md CHANGELOG.md dist/$(DIST)
	cp -r deploy/systemd dist/$(DIST)/deploy
	cp scripts/verify-soloist.sh dist/$(DIST)/scripts
	$(BUN) scripts/notices.mjs > dist/$(DIST)/THIRD_PARTY_LICENSES.txt
	tar -C dist --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --mode=u+rwX,go+rX,go-w \
		--format=gnu -cf - $(DIST) | gzip -9n > dist/$(DIST).tar.gz
	rm -rf dist/$(DIST)

## sbom: describe the release's contents and scan them (needs make dist, syft, grype)
sbom:
	syft scan file:$(BIN) --source-name soloist-hub --source-version $(VERSION) -q -o spdx-json=dist/$(DIST).spdx.json
	syft scan dir:web --exclude './node_modules' --exclude './dist' --source-name soloist-hub-web --source-version $(VERSION) -q -o spdx-json=dist/soloist-hub-$(VERSION)-web.spdx.json
	for f in dist/*.spdx.json; do grype "sbom:$$f" --fail-on high || exit 1; done

web-build:
	$(BUN) install --frozen-lockfile --cwd web
	rm -rf web/dist/assets
	$(BUN) run --cwd web build

## test: Go race tests + web unit tests (race needs cgo; the shipped binary stays CGO_ENABLED=0)
test:
	CGO_ENABLED=1 $(GO) test -race ./...
	$(BUN) run --cwd web test

## e2e: Playwright against the real hub binary and a fake Soloist
## (once: cd web && node node_modules/@playwright/test/cli.js install --only-shell chromium)
e2e: build
	$(GO) build -o bin/fake-soloist ./cmd/fake-soloist
	cd web && node node_modules/@playwright/test/cli.js test

## fake-soloist: start the fake Soloist WS for local work without Spotify (M1)
fake-soloist:
	$(GO) run ./cmd/fake-soloist --fixtures internal/upstream/fixtures

## dev: vite dev server on http://localhost:5173, using the running hub's API
dev:
	$(BUN) run --cwd web dev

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
## (semgrep runs through uv or pipx; trivy is run by hand per milestone; Socket via GitHub app)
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
	rm -rf bin dist web/dist/*
