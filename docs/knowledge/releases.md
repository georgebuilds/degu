---
type: "operations"
title: "CI, Dependabot, and Releases"
tags: ["ci", "releases", "dependabot", "signing", "wails"]
status: "stable"
generated:
  by: "human:george"
  at: "2026-12-07T00:00:00Z"
---

# CI, Dependabot, and Releases

## Continuous Integration (`.github/workflows/ci.yml`)

Every pull request and push to `main` runs three jobs under top-level `permissions: contents: read`:

1. **frontend:** `npm ci`, `npx tsc -b`, `npm test -- --run --coverage` (uploaded to Codecov), and `npm run build` (enforcing the single-file `dist/index.html` contract via `stripOrphanWorkers`).
2. **backend:** `go vet ./...`, `go build ./...`, and `go test -race -coverprofile=coverage.out -covermode=atomic ./...` (uploaded to Codecov).
3. **knowledge:** Installs `knp` (`github.com/georgebuilds/knopher/cmd/knp@v0.2.0`) and runs `knp --root docs/knowledge validate --strict --check-links-from AGENTS.md`.

## Dependabot Hygiene (`.github/dependabot.yml`)

- **`vitest` group:** Pairs `vitest` and `@vitest/*` (`@vitest/coverage-v8`) so peer-locked Vitest packages always update together.
- **`npm` group:** Batches weekly `minor` and `patch` updates across remaining npm packages while isolating breaking major upgrades (such as Preact 11 or TypeScript 7) into standalone PRs.
- **`gomod` and `github-actions` groups:** Weekly grouped updates for Go modules and GitHub Actions.

## Release Pipeline (`.github/workflows/release.yml`)

Triggered via `workflow_dispatch` with semver inputs (`major`, `minor`, `patch`) and per-platform toggles.

- **Least-Privilege Permissions:** Top-level `permissions: contents: read`; `contents: write` is scoped strictly to the final `release` job that creates the GitHub Release and uploads artifacts.
- **Wails CLI Alignment:** All platform build jobs pin `github.com/wailsapp/wails/v2/cmd/wails@v2.17.1` to match `go.mod` (`v2.17.1`).
- **macOS (`macos-14`, Apple Silicon):** Builds `degu.app` and `degu-cli-*-darwin-arm64` with embedded SPA + `/ffmpeg/*` assets, signs inside-out with Developer ID Application certificates, notarizes both in parallel via `notarytool`, staples `degu.app`, archives via `ditto --sequesterRsrc`, and publishes `.sha256` sidecars.
- **Linux (`ubuntu-24.04`):** Installs `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`, builds the Wails GUI with `-tags webkit2_41` (`linux/amd64`), and builds pure-Go (`CGO_ENABLED=0`) headless CLI binaries for both `linux/amd64` and `linux/arm64` with `.sha256` sidecars.
- **Windows (`windows-2022`):** Builds `degu.exe` and `degu-cli-*-windows-amd64.exe`, signs both via `azure/artifact-signing-action` pinned to commit SHA `c7ab2a863ab5f9a846ddb8265964877ef296ee82` (`v2.0.0`), verifies `Get-AuthenticodeSignature` status `Valid`, and publishes `.zip` and `.sha256` artifacts.
- **CLI Self-Update (`internal/api/selfupdate.go`):** Headless CLI binaries check `/api/check-update` and apply verified updates via `/api/apply-update` by verifying the downloaded binary against its `.sha256` sidecar before atomic replacement.

## Related

- [Architecture](architecture.md)
- [Storage and HTTP API](storage-and-api.md)
