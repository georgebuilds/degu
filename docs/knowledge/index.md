---
okf_version: "0.3"
title: "degu Knowledge Bundle"
description: "Architecture, storage and HTTP API, media and people workflows, and release pipelines for degu."
x-knopher:
  require_version: "0.3"
  require_root_fields: [title, description]
  require_fields: [title, tags, generated.at]
  require_extension_prefix: true
  check_orphans: true
  check_index_coverage: true
  fail_on_unresolved: true
---

# degu Knowledge Bundle

Authoritative repository documentation for `degu`, a local-first media browser that travels with your files as a Wails desktop app, a headless Go CLI server, or a standalone Chromium File System Access fallback.

- [Activity Log](log.md)

## Concepts

- [Architecture](architecture.md)
- [Storage and HTTP API](storage-and-api.md)
- [Media, FFmpeg, and People](media-and-people.md)
- [CI, Dependabot, and Releases](releases.md)
