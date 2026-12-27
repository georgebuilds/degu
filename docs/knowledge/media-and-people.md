---
type: "reference"
title: "Media, FFmpeg, and People"
tags: ["media", "ffmpeg", "thumbnails", "people", "metadata"]
status: "stable"
generated:
  by: "human:george"
  at: "2026-12-18T00:00:00Z"
---

# Media, FFmpeg, and People

`degu` organizes local media workflows into four modes hosted by `AppShell` and `ModeRail` (`src/components/AppShell.tsx`): **Triage** (default), **Library**, **Tags**, and **People**.

## Offline FFmpeg WASM (Video Trim and Metadata Scrubbing)

- **Shared Loader (`src/lib/ffmpeg-trim.ts`, `src/lib/video-trim-scope.ts`):** Pins the worker, core and util packages to `0.13.0` (FFmpeg 9.0.2). Vite bundles the module worker into the single-file app. Trim and scrub share the single-threaded Asyncify core, which runs without `SharedArrayBuffer` or cross-origin isolation. Degu reads media through its storage driver, since FFmpeg 0.13 disables its own network protocols.
- **Local-First Offline Execution:** In Wails desktop, headless CLI server, and Vite dev/preview modes, `loadFFmpegCoreAssetURLs` fetches `/ffmpeg/ffmpeg-core.js` and `/ffmpeg/ffmpeg-core.wasm` from the local server. In HTTP storage mode a failed asset request surfaces the local error. The next operation can retry the worker load.
- **SRI-Verified Standalone FSA Fallback:** When running the standalone single-file `dist/index.html` without sibling `/ffmpeg/*` assets (e.g. `file:` protocol), `loadFFmpegCoreAssetURLs` falls back to jsDelivr only after verifying every asset's SHA-256 digest via `crypto.subtle.digest` against `FFMPEG_CORE_SHA256` (validated against `node_modules/@ffmpeg/core` in `scripts/build-embed.mjs` and `src/lib/video-trim-scope.test.ts`).
- **Stream-Copy Trim (`trimVideoStreamCopy`):** Runs `-c copy` keyframe-snapped cuts up to `MAX_TRIM_INPUT_BYTES` (512 MiB) and exports to a sibling file via `/api/save/` (auto-numbering colliding siblings like `clip.trimmed-2.mp4` when `showSaveFilePicker` is unavailable), `showSaveFilePicker`, or browser `<a download>` fallback.
- **Scrub Metadata (`src/components/ScrubMetadataModal.tsx`, `src/lib/scrub-metadata.ts`, `src/lib/ffmpeg-scrub.ts`):** Strips EXIF and container metadata (`-map_metadata -1 -c copy`) across single or multiple files, or edits container metadata fields (`-metadata key=value -c copy`, video-only in v1), overwriting the target via `createWritable` / `/api/save/?overwrite=1`.

## Cross-Platform Thumbnailing (`internal/api/thumb.go`)

- **Platform Backends:** Uses macOS `qlmanage` (with `--` before the source path to prevent flag injection; empty output returns an error instead of caching a blank placeholder) when running on darwin; falls back on all platforms to pure-Go decoding and bilinear downscaling for JPEG, PNG, and GIF, and to external `ffmpeg` (also checking Homebrew paths on darwin and suppressing console windows on Windows) for videos and additional formats. Returns `501 Not Implemented` when no decoder is available for a format rather than `500`.
- **Concurrency and Caching:** Per-key singleflight deduplicates identical requests while a `runtime.NumCPU()` semaphore bounds total concurrent thumbnail workers. Cache directories use mode `0700` (with unique `os.MkdirTemp` fallback when `os.UserCacheDir()` fails), generated thumbnails use mode `0600`, and cache lookups verify regular files via `os.Lstat`. Disk cache keys hash `path + size + mtime + width`. Responses emit `ETag: "<key>"` and `Cache-Control: no-cache` so browsers revalidate via `If-None-Match` (`304`) and immediately refresh thumbnails after edits or metadata scrubs.

## People Mode and Manual Face Regions

- **Manual Face Tagging (`PeopleScreen.tsx`, `FaceOverlay.tsx`, `src/lib/people.ts`):** Server/desktop mode supports creating, renaming, and deleting people, drawing normalized (`x`, `y`, `w`, `h`) face-region boxes over image previews, assigning them to people, and browsing all images tagged to a person. Face tagging is strictly manual; there is no automated face recognition or clustering.
- **Driver Capability Gating (`DriverCapabilities.people`):** `ModeRail`, `SettingsModal`, `AppShell`, and `PreviewModal` gate People mode and `FaceOverlay` on `hasDriverCapability('people')`. In Drop-on-Drive FSA mode (`capabilities.people = false`), People controls and the image `Faces` overlay are hidden, and a saved `people` default start screen falls back to **Triage** without overwriting `localStorage`.
- **Lifecycle Integrity:** Deleting or renaming media files or folders automatically cleans up or rewrites `face_region.rel_path` rows in `degu.db`.

## Related

- [Architecture](architecture.md)
- [Storage and HTTP API](storage-and-api.md)
