.PHONY: build cli app dev test test-go test-js clean install tree-bootstrap tree-teardown

VERSION ?= dev
BIN     := bin/degu
LDFLAGS := -s -w -X main.version=$(VERSION)

UNAME_S := $(shell uname -s 2>/dev/null || echo Unknown)
WAILS_TAGS :=
WAILS_PLATFORM :=
ifeq ($(UNAME_S),Darwin)
  WAILS_PLATFORM := -platform darwin/arm64
else ifeq ($(UNAME_S),Linux)
  WAILS_TAGS := $(shell pkg-config --exists webkit2gtk-4.1 2>/dev/null && echo "-tags webkit2_41")
endif

# Default = the desktop app (Wails). `make cli` builds the headless CLI.
build: app

app: ## Wails-wrapped desktop app in build/bin/
	@wails build $(WAILS_PLATFORM) $(WAILS_TAGS) -ldflags "$(LDFLAGS)"
	@echo "==> build/bin/ ($(VERSION))"

cli: ## headless CLI binary at bin/degu (no Wails)
	@npm run build:embed
	@mkdir -p bin
	@go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/degu
	@echo "==> $(BIN) ($(VERSION))"

dev: ## Wails dev server with HMR
	@wails dev $(WAILS_TAGS)

test: test-js test-go

test-go:
	@go test ./...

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
