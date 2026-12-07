#!/bin/sh
#
# Tear down worktree-local dependencies, build outputs, and test artifacts for
# degu while preserving shared Go (GOMODCACHE / GOCACHE) and npm caches for
# sibling worktrees.

set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

# Remove worktree-local frontend dependencies and Vite build outputs.
rm -rf -- "$ROOT/node_modules" "$ROOT/dist" "$ROOT/dist-ssr"

# Remove worktree-local test coverage directories and profiles.
rm -rf -- "$ROOT/coverage"
rm -f -- "$ROOT/coverage.out" "$ROOT/coverage.txt" "$ROOT/coverage.html"
find "$ROOT" -path "$ROOT/.git" -prune -o \( -type f -o -type l \) -name '*.out' -exec rm -f -- {} +

# Remove worktree-local compiled Go / Wails binaries and staged embed output.
rm -rf -- "$ROOT/bin" "$ROOT/build/bin" "$ROOT/frontend"
rm -f -- "$ROOT/degu" "$ROOT/degu.exe" "$ROOT/internal/server/static/index.html"
rm -rf -- "$ROOT/internal/server/static/ffmpeg"

printf 'degu worktree teardown complete (shared Go and npm caches preserved).\n'
