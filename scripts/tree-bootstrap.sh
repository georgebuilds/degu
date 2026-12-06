#!/bin/sh
#
# Bootstrap a git worktree for degu (Go backend + Preact/Vite frontend).
#
# - Checks for the Go toolchain on PATH (plus /usr/local/go/bin and $HOME/.local/bin).
# - Ensures shared Go cache directories (GOMODCACHE / GOCACHE) exist so sibling
#   worktrees reuse downloaded modules and compiled build artifacts, and runs
#   `go mod download` when `go` is available (logging a warning and continuing
#   with exit 0 if `go` is absent).
# - Hydrates frontend `node_modules` idempotently using the shared npm cache
#   (`npm ci --prefer-offline --no-audit --no-fund`), skipping reinstall when
#   `node_modules` already matches `package-lock.json` and the current Node ABI.

set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

for candidate_dir in /usr/local/go/bin "${HOME:-}/.local/bin"; do
	if [ -n "$candidate_dir" ] && [ -d "$candidate_dir" ]; then
		case ":$PATH:" in
			*":$candidate_dir:"*) ;;
			*) PATH="$PATH:$candidate_dir" ;;
		esac
	fi
done
export PATH

# --- Go backend ---
if command -v go >/dev/null 2>&1; then
	gomodcache_dir="${GOMODCACHE:-$(go env GOMODCACHE)}"
	gocache_dir="${GOCACHE:-$(go env GOCACHE)}"

	if [ -n "$gomodcache_dir" ] && [ "$gomodcache_dir" != "off" ]; then
		mkdir -p "$gomodcache_dir"
		export GOMODCACHE="$gomodcache_dir"
	fi

	if [ -n "$gocache_dir" ] && [ "$gocache_dir" != "off" ]; then
		mkdir -p "$gocache_dir"
		export GOCACHE="$gocache_dir"
	fi

	printf 'degu worktree bootstrap (go): %s\n' "$(go version)"
	printf '  GOMODCACHE=%s\n' "${gomodcache_dir:-<default>}"
	printf '  GOCACHE=%s\n' "${gocache_dir:-<default>}"

	if [ -f "$ROOT/go.mod" ]; then
		go mod download
	fi
else
	cache_root="${XDG_CACHE_HOME:-${HOME:-/tmp}/.cache}"
	gocache_dir="${GOCACHE:-$cache_root/go-build}"
	gopath_dir="${GOPATH:-${HOME:-/tmp}/go}"
	gomodcache_dir="${GOMODCACHE:-$gopath_dir/pkg/mod}"

	if [ -n "$gocache_dir" ] && [ "$gocache_dir" != "off" ]; then
		mkdir -p "$gocache_dir"
	fi
	if [ -n "$gomodcache_dir" ] && [ "$gomodcache_dir" != "off" ]; then
		mkdir -p "$gomodcache_dir"
	fi

	printf 'warning: go toolchain not found (checked PATH, /usr/local/go/bin, %s/.local/bin); shared Go cache dirs prepared, skipping go mod download.\n' "${HOME:-~}" >&2
fi

# --- Frontend (Node / npm) ---
lock_hash() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		cksum "$1" | awk '{print $1 "-" $2}'
	fi
}

if [ -f "$ROOT/package.json" ]; then
	if ! command -v npm >/dev/null 2>&1; then
		printf 'error: npm not found on PATH; install Node.js (see .nvmrc) to hydrate frontend dependencies.\n' >&2
		exit 1
	fi

	npm_cache_dir="${npm_config_cache:-${NPM_CONFIG_CACHE:-$(npm config get cache)}}"
	if [ -n "$npm_cache_dir" ]; then
		mkdir -p "$npm_cache_dir"
		export npm_config_cache="$npm_cache_dir"
	fi

	node_ver="$(node -v 2>/dev/null || printf 'unknown')"
	npm_ver="$(npm -v 2>/dev/null || printf 'unknown')"
	printf 'degu worktree bootstrap (node): node %s, npm %s\n' "$node_ver" "$npm_ver"
	printf '  npm_config_cache=%s\n' "${npm_cache_dir:-<default>}"

	stamp_file="$ROOT/node_modules/.tree-bootstrap-stamp"
	if [ -f "$ROOT/package-lock.json" ]; then
		desired_stamp="$(lock_hash "$ROOT/package-lock.json") ${node_ver}-$(uname -s)-$(uname -m)"
		if [ -d "$ROOT/node_modules" ] && [ -f "$ROOT/node_modules/.package-lock.json" ] && [ -f "$stamp_file" ] && [ "$(cat "$stamp_file")" = "$desired_stamp" ]; then
			printf '  node_modules already matches package-lock.json; skipping npm ci.\n'
		else
			npm ci --prefer-offline --no-audit --no-fund
			printf '%s\n' "$desired_stamp" > "$stamp_file"
		fi
	else
		npm install --prefer-offline --no-audit --no-fund
	fi
fi

printf 'degu worktree bootstrap complete.\n'
