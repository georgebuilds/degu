---
type: "reference"
title: "Storage and HTTP API"
tags: ["sqlite", "storage", "api", "security", "migration"]
status: "stable"
generated:
  by: "human:george"
  at: "2026-12-07T00:00:00Z"
---

# Storage and HTTP API

In desktop and CLI server modes, `degu` stores all metadata in `<root>/degu.db` via `modernc.org/sqlite` (pure Go, single-writer `SetMaxOpenConns(1)`, WAL mode, `foreign_keys(on)`, `busy_timeout(5000)`, `synchronous(normal)`).

## SQLite Schema and URI Handling

- **Schema v1 (`internal/db/schema.sql`):** `file_tag(rel_path, tag)`, `tag_created_at(tag, created_at)`, `last_reviewed(rel_path, reviewed_at)`, and `video_loop(rel_path, loop_id, start_sec, end_sec)`. All paths are canonical forward-slash relative paths under the media root.
- **Schema v2 (`internal/db/db.go`):** `person(id, name, created_at)` and `face_region(id, rel_path, person_id, x, y, w, h, source, confidence)` indexed by `rel_path` and `person_id`, with `ON DELETE SET NULL` on `person_id`.
- **DSN Escaping (`sqliteFileURI`):** `db.Open` builds an RFC 8089 `file:` URI using `net/url.URL` across Unix paths, Windows drive-letter paths (`C:\...`), and Windows UNC paths (`\\server\share\...`) so folder names containing `#`, `?`, `%`, or spaces open without truncating query pragmas.
- **Legacy Migration (`internal/db/legacy_import.go`, `internal/api/legacy_import.go`):** When `degu.db` is empty and `<root>/index.json` exists, `GET /api/legacy-index/status` surfaces an import prompt (`MigrationScreen`). `POST /api/legacy-index/import` reads `index.json` directly from disk, verifies surviving files, imports rows into SQLite, removes `index.json`, and streams progress as Server-Sent Events.

## HTTP API Security Invariants

1. **Loopback CSRF and DNS-Rebinding Guard (`originGuard`):** Enabled on the headless CLI (`EnableOriginGuard: true`). Requires `Host` to match `localhost:<port>` or `127.0.0.1:<port>`, rejects `Sec-Fetch-Site: cross-site`, and requires an allowlisted loopback `Origin` on `POST`, `PUT`, `DELETE`, and `PATCH`.
2. **Path Containment (`SafeJoin` in `internal/api/path.go`):** Canonicalizes relative paths, evaluates symlinks on existing targets and nearest existing ancestors, and rejects any traversal escaping `root`.
3. **Media-Only File Surface (`isReservedFilename`, `isServableExt`):** Enforced across `/api/file/*`, `/api/thumb/*`, `/api/save/*`, and `/api/move` (`/api/move/batch`). Only whitelisted image, video, and audio extensions are servable; `.json`, `.env`, hidden segments, `degu.db*`, and `index.json*` cannot be read, thumbnailed, overwritten, moved, or deleted via HTTP.
4. **Atomic Metadata Cascade:** Deleting a file or empty directory (`internal/api/file.go`) deletes matching rows across `file_tag`, `last_reviewed`, `video_loop`, and `face_region`. Renaming files or folders (`internal/api/move.go`) updates all four tables inside one SQLite transaction (using rune-safe `substr` prefix updates for folders) and rolls back renames and DB rows on failure.

## Endpoint Summary

| Route | Methods | Purpose |
|---|---|---|
| `/api/healthz`, `/api/info` | `GET` | Liveness probe; server version and connected root |
| `/api/scan`, `/api/stats` | `GET` | Recursive media listing; byte breakdowns by kind, extension, and tag |
| `/api/tags` | `GET`, `PUT` | Full tag, video-loop, and timestamp state |
| `/api/file/{path}` | `GET`, `HEAD`, `DELETE` | Range-capable media streaming (`ETag`); file/empty-dir delete with DB cleanup |
| `/api/thumb/{path}` | `GET`, `HEAD` | On-demand PNG thumbnails with `ETag` and `Cache-Control: no-cache` |
| `/api/save/{path}` | `PUT`, `POST` | Atomic temp-file write (4 GiB cap, `?overwrite=1` opt-in) |
| `/api/move`, `/api/move/batch` | `POST` | Atomic no-overwrite rename of media files or folders with DB cascade |
| `/api/people`, `/api/people/{id}` | `GET`, `POST`, `PUT`, `DELETE` | Person CRUD (`201 Created` sets `Content-Type` and `Cache-Control` before status) |
| `/api/faces`, `/api/faces/{id}`, `/api/faces/by-person/{id}` | `GET`, `POST`, `PUT`, `DELETE` | Manual face-region CRUD |
| `/api/legacy-index/status`, `/api/legacy-index/import` | `GET`, `POST` | Probe and SSE-streamed import of legacy `index.json` |
| `/api/check-update`, `/api/apply-update` | `GET`, `POST` | GitHub release check and SHA-256-verified CLI self-update |

## Related

- [Architecture](architecture.md)
- [Media, FFmpeg, and People](media-and-people.md)
