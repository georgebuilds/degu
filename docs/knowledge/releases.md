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

CI checks every pull request and push to `main` with `contents: read`.

1. **frontend:** `npm ci`, `npx tsc -b`, `npm test -- --run --coverage` (uploaded to Codecov), and `npm run build` (enforcing the single-file `dist/index.html` contract via `stripOrphanWorkers`).
2. **backend:** `go vet ./...`, `go build ./...`, and `go test -race -coverprofile=coverage.out -covermode=atomic ./...` on `ubuntu-latest` (uploaded to Codecov).
3. **backend-windows:** `go vet ./...`, `go build ./...`, and `go test ./...` on `windows-latest` to catch Windows path, SQLite URI, and filesystem regressions.
4. **knowledge:** Verifies the pinned knp v0.2.1 release checksum and validates the knowledge bundle plus repository-relative links in AGENTS.md and README.md.

CI skips the Go steps only for a nonempty UTF-8 edit to the existing regular root README. It compares the entire PR from its merge base and the prospective merge against the base tip, or the before and after trees on a push. Other paths, type changes and uncertain comparisons take full CI. The frontend always runs because Tailwind scans Markdown for CSS utilities. For README edits, both required application checks also require successful documentation validation, and the optional Windows job skips.

## Dependabot Hygiene (`.github/dependabot.yml`)

- **`vitest` group:** Pairs `vitest` and `@vitest/*` (`@vitest/coverage-v8`) so peer-locked Vitest packages always update together.
- **`npm` group:** Batches weekly `minor` and `patch` updates across remaining npm packages while isolating breaking major upgrades (such as Preact 11 or TypeScript 7) into standalone PRs.
- **`gomod` and `github-actions` groups:** Weekly grouped updates for Go modules and GitHub Actions.

## Release Pipeline (`.github/workflows/release.yml`)

Triggered via `workflow_dispatch` with semver inputs (`major`, `minor`, `patch`), per-platform build toggles (`build_mac`, `build_linux`, `build_windows`), and signing toggles (`sign_mac` default `true`, `sign_windows` default `false`).

- **Least-Privilege Permissions:** Top-level `permissions: contents: read`; `contents: write` is scoped strictly to the final `release` job that creates the GitHub Release and uploads artifacts.
- **Wails CLI Alignment:** All platform build jobs pin `github.com/wailsapp/wails/v2/cmd/wails@v2.17.1` to match `go.mod` (`v2.17.1`).
- **macOS (`macos-15`, Apple Silicon):** Builds `degu.app` and `degu-cli-*-darwin-arm64` with embedded SPA + `/ffmpeg/*` assets. When `sign_mac` is `true` and Apple secrets are set, it attempts Developer ID inside-out signing, parallel `notarytool` notarization, and stapling. If `sign_mac` is `false`, secrets are missing, or cert import / signing / notarization fails, the job cleanly falls back to ad-hoc signing (`codesign --force --deep --sign -`), archives via `ditto --sequesterRsrc`, publishes `.sha256` sidecars, and exposes `mac_signed=true|false` so release notes either confirm Apple notarization or provide `xattr -cr` instructions.
- **Linux (`ubuntu-24.04`):** Installs `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`, builds the Wails GUI with `-tags webkit2_41` (`linux/amd64`), and builds pure-Go (`CGO_ENABLED=0`) headless CLI binaries for both `linux/amd64` and `linux/arm64` with `.sha256` sidecars.
- **Windows (`windows-2022`):** Builds `degu.exe` and `degu-cli-*-windows-amd64.exe` and publishes `.zip` and `.sha256` artifacts. Authenticode signing via `azure/artifact-signing-action` pinned to commit SHA `c7ab2a863ab5f9a846ddb8265964877ef296ee82` (`v2.0.0`) plus `Get-AuthenticodeSignature` verification is opt-in via `sign_windows: true` (default `false`); `windows_signed=true|false` drives accurate release notes.
- **Asset Collection & Release Guard:** The `release` job downloads all platform artifacts with `merge-multiple: true`, collects every file under `artifacts/` via `find`, verifies non-zero assets and per-platform presence for every succeeded build job before calling `gh release create`, and attaches all assets directly so an empty release cannot be published.
- **CLI Self-Update (`internal/api/selfupdate.go`):** Headless CLI binaries (`darwin/arm64`, `linux/amd64`, `linux/arm64`, `windows/amd64`) check `/api/check-update` (resolving CLI binary download links rather than GUI archives) and apply verified updates via `/api/apply-update` by verifying the downloaded binary against its `.sha256` sidecar before atomic replacement.

## Related

- [Architecture](architecture.md)
- [Storage and HTTP API](storage-and-api.md)

## Project website

The Pages workflow publishes `landing/` at the [Degu project site](https://georgebuilds.github.io/degu/). Each desktop button and checksum points to a specific tagged release. Before updating them, download the three GUI archives and verify their SHA-256 sidecars and first-launch notes. Keep the version label, release notes and both languages in sync. The separate latest-release link works between website updates. The library image matches the [README screenshot](https://github.com/georgebuilds/degu/blob/main/docs/screenshots/library.png). Website shares use the 1200 × 630 `degu-og.png`.
