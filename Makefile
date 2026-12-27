.PHONY: build cli app dev test test-go test-js clean install tree-bootstrap tree-teardown

VERSION ?= dev
BIN     := bin/degu
LDFLAGS := -s -w -X main.version=$(VERSION)

# Default builds the desktop app. `make cli` builds the headless CLI.
build: app

app: ## Native desktop app in build/bin/
	@npm run build:embed
	@bash scripts/build-desktop.sh "$(VERSION)"

cli: ## Headless CLI binary at bin/degu
	@npm run build:embed
	@mkdir -p bin
	@go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/degu
	@echo "==> $(BIN) ($(VERSION))"

dev: app ## Rebuild and open the desktop app against this directory
	@case "$$(go env GOOS)" in \
	  darwin) build/bin/degu.app/Contents/MacOS/degu "$(CURDIR)" ;; \
	  windows) build/bin/degu.exe "$(CURDIR)" ;; \
	  *) build/bin/degu "$(CURDIR)" ;; \
	esac

test: test-js test-go

test-go:
	@go test $$(if [ "$$(go env GOOS)" = linux ]; then echo "-tags gtk3"; fi) ./...

test-js:
	@npm test

install: cli
	@mkdir -p "$${HOME}/.local/bin"
	@install -m 0755 $(BIN) "$${HOME}/.local/bin/degu"
	@echo "==> installed to $${HOME}/.local/bin/degu"

clean:
	@rm -rf bin dist build/bin internal/server/static/index.html internal/server/static/ffmpeg

tree-bootstrap: ## Prepare a git worktree (Go caches/modules + frontend node_modules)
	@./scripts/tree-bootstrap.sh

tree-teardown: ## Remove worktree-local artifacts while keeping shared caches
	@./scripts/tree-teardown.sh
