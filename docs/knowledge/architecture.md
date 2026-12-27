---
type: "architecture"
title: "Architecture"
tags: ["architecture", "go", "preact", "wails", "offline"]
status: "stable"
generated:
  by: "human:george"
  at: "2026-12-18T00:00:00Z"
---

# Architecture

`degu` is a local-first media browser composed of a Preact 10 + TypeScript + Tailwind CSS v4 single-file SPA and a Go 1.26 backend (`net/http` + pure-Go SQLite via `modernc.org/sqlite`).

## Runtime Modes

1. **Wails Desktop App (`main.go`):** Wails 3 serves the same embedded HTTP handler as the CLI in WKWebView, WebKitGTK 4.1 (GTK 3), or WebView2. Without a path argument, the app opens the folder containing the binary or macOS bundle. Wails acquires a single-instance ID derived from the canonical media root before opening SQLite. A second launch of that root activates the existing window. Different roots open separate windows. The window closes after the frontend acknowledges `degu:before-close` or after 1.5 seconds. Linux and Windows serve media over a token-scoped loopback endpoint so WebKitGTK and WebView2 can stream ranges. macOS preserves the bundle identity, folder permission descriptions and App Translocation guidance.
2. **Headless CLI Server (`cmd/degu/`):** Binds loopback (`127.0.0.1:7878` or IPv6 `[::1]` via `net.JoinHostPort`, scanning up to 32 ports if busy), serves the embedded SPA and `/api/*` with `EnableOriginGuard: true` and `SelfUpdate: true`, and optionally opens the default browser (checking `DISPLAY`/`WAYLAND_DISPLAY` and detaching with `Setsid` on Linux). Uses `ReadHeaderTimeout: 15s` without a global `ReadTimeout` so multi-gigabyte video saves to `/api/save/` do not time out.
3. **Drop-on-Drive FSA Fallback (`dist/index.html`):** When `/api/info` is unreachable on boot (`src/app.tsx`), the SPA connects via Chromium's File System Access API (`src/lib/fsa-driver.ts`) and persists tags and loops in `index.json` at the folder root.

## Frontend Driver Abstraction

All screens and pure helpers operate against the `StorageDriver` contract (`src/lib/storage-driver.ts`), which exposes `DriverCapabilities` (`hasDriverCapability`) for HTTP-only features:

- `HttpDriver` (`src/lib/http-driver.ts`) exposes an FSA-shaped `HttpDirectoryHandle` (`src/lib/http-handles.ts`) backed by `/api/*` (`src/lib/api-client.ts`), with `capabilities.people = true`.
- `FsaDriver` (`src/lib/fsa-driver.ts`) wraps a native `FileSystemDirectoryHandle` persisted across reloads in IndexedDB (`src/lib/handle-store.ts`), with `capabilities.people = false`.

## Embedded Assets and Cross-Origin Isolation

- `vite.config.ts` bundles the SPA into a single `dist/index.html` (`vite-plugin-singlefile`) and serves local single-threaded `@ffmpeg/core` assets at `/ffmpeg/*` during `vite dev` and `vite preview` without polluting `dist/`.
- `scripts/build-embed.mjs` stages `dist/index.html` and `node_modules/@ffmpeg/core/dist/esm/{ffmpeg-core.js,ffmpeg-core.wasm}` into `internal/server/static/`, which `internal/server/embed.go` embeds via `//go:embed all:static`.
- `internal/server/server.go` applies `Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Embedder-Policy: require-corp`, and `Cross-Origin-Resource-Policy: same-origin` (relaxed to `cross-origin` on media/thumbnail responses). Because `@ffmpeg/core` is single-threaded, trim and metadata scrub work offline even under custom desktop schemes (`wails://wails/`) where `SharedArrayBuffer` is unavailable.

## Bug reports

Settings includes a bug report form with a copyable draft and an email fallback. The only selectable diagnostics are mode, OS family, and the version when available. The form shows these fields before inclusion and leaves them off by default.

Builds with an HTTPS `VITE_DEGU_FEEDBACK_URL` also offer direct submission. The release workflow reads this endpoint from the public `DEGU_FEEDBACK_URL` repository variable. The service accepts a JSON POST with a description in `message` and optional `diagnostics` text. It confirms receipt with a JSON `reference` after writing to a private queue. Configure the relay for the shipped client origins, including the desktop webview and local browser, and enforce request size and abuse limits at the service. Build configuration contains the URL only.

DigitalOcean hosts the source in `ops/feedback/relay.cjs` as a raw HTTP action in a dedicated Functions namespace. Provider CORS supports the local browser and desktop origins. The action validates at most 8 KiB of JSON, uses a domain-scoped sending credential, and mails one fixed private recipient. A 30-minute Resend idempotency slot caps accepted deliveries at 48 per UTC day across function instances. An identical request during the same slot gets the original receipt. The form retains unsuccessful drafts so they can be copied or sent by email.

## Related

- [Storage and HTTP API](storage-and-api.md)
- [Media, FFmpeg, and People](media-and-people.md)
- [CI, Dependabot, and Releases](releases.md)
