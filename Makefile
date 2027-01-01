# twtxterd — run `make help` for the list of targets.

GO        ?= go
NPM       ?= npm
BIN       ?= bin
APP       := twtxterd
WEB       := web
DIST      := internal/webui/dist
VERSION   ?= $(shell git describe --tags --exact-match 2>/dev/null | sed 's/^v//')
LDFLAGS   := -s -w $(if $(VERSION),-X main.version=$(VERSION))
TWTXTER   ?= ../twtxter
# The goreleaser `make snapshot` runs, pinned as in twtxter; GORELEASER=goreleaser
# uses one on the PATH instead.
GORELEASER ?= $(GO) run github.com/goreleaser/goreleaser/v2@v2.20.2

.DEFAULT_GOAL := build
.PHONY: help work web-deps web types mocksnap emoji build devpod dev-mock dev-phone prototype snapshot prune-releases check test vet fmt fmt-check lint suite smoke ui-check clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[1m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

work: ## Create go.work linking the twtxter checkout in $(TWTXTER)
	@test -f go.work || $(GO) work init . $(TWTXTER)
	@echo "go.work uses: . $(TWTXTER)"

web-deps:
	@test -d $(WEB)/node_modules || $(NPM) --prefix $(WEB) ci --no-fund --no-audit

web: web-deps ## Build the web client into the binary's embed folder
	@find $(DIST) -mindepth 1 ! -name .keep -delete
	VITE_APP_VERSION=$(or $(VERSION),0.1.0-dev) $(NPM) --prefix $(WEB) run build

types: ## Generate web/src/api/types.gen.ts from internal/api
	$(GO) tool tygo generate

mocksnap: ## Regenerate the prototype's mock data from twtxter's fixtures (AT=<generatedAt> keeps its twts and hashes)
	$(GO) run ./tools/mocksnap $(if $(AT),-at $(AT))

emoji: ## Regenerate the composer's emoji table from twtxter's emoji package
	$(GO) run ./tools/emojijson

build: ## Build bin/twtxterd (with the web client if `make web` ran)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)/$(APP) ./cmd/$(APP)

devpod: ## Run a pod following twtxter's fixture feeds (ada, bob and carol on it), logging every fetch
	$(GO) run ./tools/devpod $(DEVPOD_FLAGS)

dev-mock: web-deps ## Run the web client on the mock API, no Go server
	$(NPM) --prefix $(WEB) run dev:mock

dev-phone: web-deps ## Like dev-mock, but open to a phone on the same Wi-Fi (it prints the address)
	$(NPM) --prefix $(WEB) run dev:mock -- --host 0.0.0.0

prototype: web-deps ## Build the static clickable prototype into web/dist-prototype
	$(NPM) --prefix $(WEB) run build:prototype

snapshot: ## Build every release archive into dist/, web client included, publishing nothing
	$(GORELEASER) release --snapshot --clean

prune-releases: ## After publishing: delete the files of releases older than the newest five (needs GITEA_TOKEN)
	tools/prune-release-files.sh 5

test: ## Run the Go and web tests
	$(GO) test -race ./...
	$(NPM) --prefix $(WEB) test

vet: ## Run go vet
	$(GO) vet ./...

fmt: ## Format the Go code
	gofmt -w .

fmt-check:
	@out=$$(gofmt -l . | grep -v '^$(WEB)/'); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi

check: fmt-check vet types ## Formatting, vet, generated types up to date, type check and tests
	@git diff --quiet -- $(WEB)/src/api/types.gen.ts || (echo "types.gen.ts is stale: commit make types" && exit 1)
	@# Releases build without go.work: go.mod must stand on its own.
	@GOWORK=off $(GO) mod tidy -diff >/dev/null || (echo "go.mod is untidy without go.work: run GOWORK=off go mod tidy" && exit 1)
	$(NPM) --prefix $(WEB) run typecheck
	$(MAKE) lint
	$(MAKE) test

lint: ## Lint and format-check the web client (biome)
	$(NPM) --prefix $(WEB) run lint

MOCK_URL ?= http://127.0.0.1:5179
ui-check: ## Check the running prototype (make dev-mock) in headless Chrome: widths, corners, axe, keyboard
	cd $(WEB) && node scripts/audit.mjs $(MOCK_URL) shots
	cd $(WEB) && node scripts/corners.mjs $(MOCK_URL) shots
	cd $(WEB) && node scripts/a11y.mjs $(MOCK_URL) shots
	cd $(WEB) && node scripts/keys.mjs $(MOCK_URL) shots

SUITE_URL ?= $(MOCK_URL)
suite: ## Run the browser suite against the mock (make dev-mock), or a pod: SUITE_URL=http://127.0.0.1:8080 after make web devpod
	cd $(WEB) && node scripts/suite.mjs $(SUITE_URL) shots

CADDY ?= caddy
smoke: build ## Caddy in front of a real pod: certificates for verified domains only (CADDY=path to caddy)
	CADDY=$(CADDY) BIN=$(BIN)/$(APP) deploy/smoke.sh

clean: ## Remove build output and release archives
	rm -rf $(BIN) dist $(WEB)/dist-prototype
	@find $(DIST) -mindepth 1 ! -name .keep -delete
