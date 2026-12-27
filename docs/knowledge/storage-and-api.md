---
type: "reference"
title: "Storage and HTTP API"
tags: ["sqlite", "storage", "api", "security", "migration"]
status: "stable"
generated:
  by: "human:george"
  at: "2026-12-15T00:00:00Z"
---

# Storage and HTTP API

In desktop and CLI server modes, `degu` stores all metadata in `<root>/degu.db` via `modernc.org/sqlite` (pure Go, single-writer `SetMaxOpenConns(1)`, WAL mode, `foreign_keys(on)`, `busy_timeout(5000)`, `synchronous(normal)`).

## SQLite Schema and URI Handling

- **Schema v1 (`internal/db/schema.sql`):** `file_tag(rel_path, tag)`, `tag_created_at(tag, created_at)`, `last_reviewed(rel_path, reviewed_at)`, and `video_loop(rel_path, loop_id, start_sec, end_sec)`. All paths are canonical forward-slash relative paths under the media root.
- **Schema v2 (`internal/db/db.go`):** `person(id, name, created_at)` and `face_region(id, rel_path, person_id, x, y, w, h, source, confidence)` indexed by `rel_path` and `person_id`, with `ON DELETE SET NULL` on `person_id`.
- **DSN Escaping (`sqliteFileURI`):** `db.Open` builds an RFC 8089 `file:` URI using `net/url.URL` across POSIX paths (preserving literal backslashes as `%5C`), Windows drive-letter paths (`file:///C:/...`), and Windows UNC paths (empty authority `file:////server/share/...` required by SQLite) so folder names containing `#`, `?`, `%`, or spaces open without truncating query pragmas.
- **Legacy Migration (`internal/db/legacy_import.go`, `internal/api/legacy_import.go`):** When `degu.db` is empty and `<root>/index.json` exists, `GET /api/legacy-index/status` surfaces an import prompt (`MigrationScreen`). The advertised count covers distinct paths with tags, saved loops, or review timestamps. Saved loops under equivalent path spellings are merged by loop ID, and loops with negative or non-finite bounds (`startSec < 0` or `endSec <= startSec`) are skipped during import, save, and JSON parsing. `POST /api/legacy-index/import` reads `index.json` directly from disk, verifies surviving regular files, imports their metadata into SQLite, removes `index.json`, and streams progress as Server-Sent Events (treating `http.Flusher` as optional so Wails desktop webviews work cleanly).

## HTTP API Security Invariants

1. **Loopback CSRF and DNS-Rebinding Guard (`originGuard`):** Enabled on the headless CLI (`EnableOriginGuard: true`). Requires `Host` to match `localhost:<port>`, `127.0.0.1:<port>`, or `[::1]:<port>`, rejects `Sec-Fetch-Site: cross-site`, and requires an allowlisted loopback `Origin` on `POST`, `PUT`, `DELETE`, and `PATCH`.
   Windows and Linux desktop builds also serve media ranges through a read-only loopback listener. Each process requires a randomly generated URL token, the expected Host, and an allowed Origin or Referer when present.
2. **Path Containment (`SafeJoin` in `internal/api/path.go`):** Canonicalizes relative paths, handles trailing-separator drive and UNC roots (`E:\`, `\\nas\share\`, `/`), evaluates symlinks on existing targets and nearest existing ancestors, and rejects any traversal escaping `root`.
3. **Media-Only File Surface (`isReservedFilename`, `isServableExt`):** Enforced across `/api/file/*`, `/api/thumb/*`, `/api/save/*`, and `/api/move` (`/api/move/batch`). Only whitelisted regular image, video, and audio files are servable; `.json`, `.env`, hidden segments, Windows DOS device stems (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`), `degu.db*`, and `index.json*` cannot be read, thumbnailed, overwritten, moved, or deleted via HTTP. `/api/file/*` sets `X-Content-Type-Options: nosniff` on all media responses and `Content-Security-Policy: sandbox` on SVG responses, and the SPA refuses to open `image/svg+xml` via same-origin `blob:` URLs in "View in a new tab". Scans and stats skip Unix dotfiles, Windows recycle/system folders (`$RECYCLE.BIN`, `RECYCLER`, `System Volume Information`), and Windows hidden/system entries.
4. **Atomic Metadata Cascade:** Deleting a file or empty directory (`internal/api/file.go`) deletes matching rows across `file_tag`, `last_reviewed`, `video_loop`, and `face_region`. Renaming files or folders (`internal/api/move.go`) updates all four tables inside one SQLite transaction (using rune-safe `substr` prefix updates for folders, two-step temp sibling renames for case-only renames on APFS/NTFS, and case-insensitive Windows directory self-move checks) and rolls back renames and DB rows on failure.

## Endpoint Summary

The HTTP directory handles share a short-lived scan cache. A successful file mutation invalidates both the cached listing and any pending scan for future lookups. After a successful Library deletion, the frontend also removes the path's tags, loops, and review timestamp from the index it saves in either storage mode.

| Route | Methods | Purpose |
|---|---|---|
| `/api/healthz`, `/api/info` | `GET` | Liveness probe; server version, connected root, and optional loopback `mediaBaseUrl` |
| `/api/scan`, `/api/stats` | `GET` | Recursive media listing; byte breakdowns by kind, extension, tag, and `untaggedBytes` (used directly by `StorageStatsModal` in HTTP mode) |
| `/api/tags` | `GET`, `PUT`, `POST` | Full tag, video-loop, and timestamp state (`POST` supports `sendBeacon` flushes) |
| `/api/file/{path}` | `GET`, `HEAD`, `DELETE` | Range-capable media streaming (`ETag`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox` for SVG); file/empty-dir delete with DB cleanup |
| `/api/thumb/{path}` | `GET`, `HEAD` | On-demand PNG thumbnails with `ETag` and `Cache-Control: no-cache` |
| `/api/save/{path}` | `PUT`, `POST` | Atomic temp-file write (4 GiB cap, `?overwrite=1` opt-in, preserves Unix file permissions) |
| `/api/move`, `/api/move/batch` | `POST` | Atomic no-overwrite rename of media files or folders with DB cascade |
| `/api/people`, `/api/people/{id}` | `GET`, `POST`, `PUT`, `DELETE` | Person CRUD (`201 Created` sets `Content-Type` and `Cache-Control` before status) |
| `/api/faces`, `/api/faces/{id}`, `/api/faces/by-person/{id}` | `GET`, `POST`, `PUT`, `DELETE` | Manual face-region CRUD |
| `/api/legacy-index/status`, `/api/legacy-index/import` | `GET`, `POST` | Probe and SSE-streamed import of legacy `index.json` |
| `/api/check-update`, `/api/apply-update` | `GET`, `POST` | GitHub release check and SHA-256-verified CLI self-update |

## Related

- [Architecture](architecture.md)
- [Media, FFmpeg, and People](media-and-people.md)
