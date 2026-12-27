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
2. **backend:** Runs Go vet, build and race tests with the `gtk3` tag on Ubuntu 24.04. Coverage is uploaded to Codecov.
3. **backend-windows:** `go vet ./...`, `go build ./...`, and `go test ./...` on `windows-latest` to catch Windows path, SQLite URI, and filesystem regressions.
4. **knowledge:** Verifies the pinned knp v0.2.1 release checksum and validates the knowledge bundle plus repository-relative links in AGENTS.md and README.md.

CI skips the Go steps only for a nonempty UTF-8 edit to the existing regular root README. It compares the entire PR from its merge base and the prospective merge against the base tip, or the before and after trees on a push. Other paths, type changes and uncertain comparisons take full CI. The frontend always runs because Tailwind scans Markdown for CSS utilities. For README edits, both required application checks also require successful documentation validation, and the optional Windows job skips.

## Dependabot Hygiene (`.github/dependabot.yml`)

- **`vitest` group:** Pairs `vitest` and `@vitest/*` (`@vitest/coverage-v8`) so peer-locked Vitest packages always update together.
- **`npm` group:** Batches weekly `minor` and `patch` updates across remaining npm packages while isolating breaking major upgrades (such as Preact 11 or TypeScript 7) into standalone PRs.
- **`gomod` and `github-actions` groups:** Weekly grouped updates for Go modules and GitHub Actions.

## Release Pipeline (`.github/workflows/release.yml`)

Triggered via `workflow_dispatch` with semver inputs (`major`, `minor`, `patch`), optional `notes`, and per-platform build toggles (`build_mac`, `build_linux`, `build_windows`).

- **Least-Privilege Permissions:** Top-level `permissions: contents: read`; `contents: write` is scoped strictly to the final `release` job that creates the GitHub Release and uploads artifacts.
- **Shared package jobs.** Pull-request CI and manual releases run `scripts/build-desktop.sh` and `scripts/package-release.sh` on native Linux x64, macOS arm64 and Windows x64 runners. CI checks the archives, checksums and the extracted CLI, then assembles release notes from the actual artifacts without publishing.
- **Wails and Go.** The Wails module, JavaScript runtime and native resource generator use 3.2.0. Release builds use Go 1.26.12, with macOS 12 as the supported floor. CI trials Go 1.27.5 separately, targeting macOS 13 for that trial.
- **macOS.** Builds `degu.app` and the Apple Silicon CLI. The packager verifies the app's plist, Mach-O deployment target and ad-hoc signature. Use Finder to move the extracted app to a media folder and `xattr -cr` if quarantine blocks startup.
- **Linux.** Builds the x64 desktop with `-tags production,gtk3` and verifies GTK 3 and WebKitGTK 4.1 linkage. The packaged app and CLI open the same existing library, and the native smoke checks independent roots, same-root activation, and shutdown. The workflow saves the window screenshot with its run evidence. On hosts with restricted unprivileged user namespaces, WebKitGTK needs an AppArmor profile that allows the installed desktop executable to start its sandbox. Pure-Go CLI binaries ship for Linux x64 and arm64. [Wails WebKitGTK guidance](https://github.com/wailsapp/wails/issues/6172).
- **Windows.** Builds the x64 Windows-subsystem GUI with icon and version resources and a separate console CLI. Archives and CLI downloads are unsigned and include SHA-256 sidecars.
- **Release staging.** Preserves the archive names, archive members and standalone CLI asset names expected by shipped clients. Every selected platform must pass and staging verifies the complete set and its checksums before publishing.

## Related

- [Architecture](architecture.md)
- [Storage and HTTP API](storage-and-api.md)

## Project website

The Pages workflow publishes `landing/` at the [Degu project site](https://georgebuilds.github.io/degu/). Each desktop button and checksum points to a specific tagged release. Before updating them, download the three GUI archives and verify their SHA-256 sidecars and first-launch notes. Keep the version label, release notes and both languages in sync. The separate latest-release link works between website updates. The library image matches the [README screenshot](https://github.com/georgebuilds/degu/blob/main/docs/screenshots/library.png). Website shares use the 1200 × 630 `degu-og.png`.
