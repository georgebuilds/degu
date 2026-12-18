/**
 * Typed wrappers around the local degu HTTP API. Keep this file dependency-free
 * — it gets imported from many places, including the FSA-shaped shims that
 * back the legacy component code.
 */

export type ScanEntry = {
  path: string
  name: string
  size: number
  modTime: number
  kind: 'image' | 'video'
}

export type ScanResponse = {
  root: string
  entries: ScanEntry[]
}

export type StatsKindBreakdown = { image: number; video: number }
export type StatsExtension = { ext: string; bytes: number; files: number }
export type StatsTagBreakdown = { tag: string; bytes: number; files: number }
export type StatsResponse = {
  totalBytes: number
  totalFiles: number
  byKind: StatsKindBreakdown
  byExt: StatsExtension[]
  byTag: StatsTagBreakdown[]
  untaggedBytes?: number
}

export type InfoResponse = {
  version: string
  root: string
  /** Optional loopback base URL (e.g. Windows Wails media streamer) for direct `/api/file/` streaming. */
  mediaBaseUrl?: string
}

let mediaBaseURL = ''

/** Configure an optional loopback origin/prefix for direct media streaming (`<img>`/`<video>`). */
export function setMediaBaseURL(base: string | null | undefined): void {
  if (typeof base !== 'string' || base.trim() === '') {
    mediaBaseURL = ''
    return
  }
  mediaBaseURL = base.replace(/\/+$/, '')
}

export function getMediaBaseURL(): string {
  return mediaBaseURL
}

export type CheckUpdateResponse = {
  current: string
  latest?: string
  updateAvailable: boolean
  releaseUrl?: string
  assetUrl?: string
  publishedAt?: string
  canSelfUpdate?: boolean
  pendingRestart?: boolean
  pendingVersion?: string
  error?: string
}

export type ApplyUpdateResponse = {
  success: boolean
  newVersion?: string
  error?: string
}

const JSON_HEADERS: HeadersInit = { 'Content-Type': 'application/json' }

/** Default timeouts on JSON endpoints; fetchFile is uncapped (streamed). */
const SCAN_TIMEOUT_MS = 60_000
const STATS_TIMEOUT_MS = 30_000

/**
 * Combine a caller-supplied AbortSignal with a default timeout. Returns the
 * combined signal plus a `cancel()` to clear the timeout when the request
 * resolves on its own.
 */
// Exported for unit testing the timeout/abort composition.
export function withDefaultTimeout(
  caller: AbortSignal | undefined,
  ms: number
): { signal: AbortSignal; cancel: () => void } {
  const ctrl = new AbortController()
  const timer = setTimeout(
    () => ctrl.abort(new DOMException(`timed out after ${ms}ms`, 'TimeoutError')),
    ms
  )
  let onAbort: (() => void) | null = null
  if (caller) {
    if (caller.aborted) {
      ctrl.abort(caller.reason)
    } else {
      onAbort = () => ctrl.abort(caller.reason)
      caller.addEventListener('abort', onAbort, { once: true })
    }
  }
  const cancel = () => {
    clearTimeout(timer)
    if (caller && onAbort) caller.removeEventListener('abort', onAbort)
  }
  return { signal: ctrl.signal, cancel }
}

async function expectOk(res: Response, label: string): Promise<Response> {
  if (!res.ok) {
    let detail = res.statusText
    try {
      const j = (await res.json()) as { error?: string }
      if (j?.error) detail = j.error
    } catch {
      /* body wasn't JSON */
    }
    throw new Error(`${label}: ${res.status} ${detail}`)
  }
  return res
}

/** Forward-slash relative path → URL path with each segment encoded. */
export function encodePath(rel: string): string {
  return rel.split('/').map(encodeURIComponent).join('/')
}

export function fileURL(rel: string): string {
  return `/api/file/${encodePath(rel)}`
}

export function thumbURL(rel: string, width = 256): string {
  return `/api/thumb/${encodePath(rel)}?w=${width}`
}

export async function getInfo(signal?: AbortSignal): Promise<InfoResponse> {
  const r = await fetch('/api/info', {
    headers: { Accept: 'application/json' },
    signal,
  })
  await expectOk(r, 'GET /api/info')
  return r.json()
}

export async function checkForUpdate(signal?: AbortSignal): Promise<CheckUpdateResponse> {
  const r = await fetch('/api/check-update', {
    headers: { Accept: 'application/json' },
    signal,
  })
  await expectOk(r, 'GET /api/check-update')
  return r.json()
}

export async function applyUpdate(signal?: AbortSignal): Promise<ApplyUpdateResponse> {
  const r = await fetch('/api/apply-update', {
    method: 'POST',
    headers: { Accept: 'application/json' },
    signal,
  })
  await expectOk(r, 'POST /api/apply-update')
  return r.json()
}

export async function scanRoot(signal?: AbortSignal): Promise<ScanResponse> {
  const t = withDefaultTimeout(signal, SCAN_TIMEOUT_MS)
  try {
    const r = await fetch('/api/scan', {
      headers: { Accept: 'application/json' },
      signal: t.signal,
    })
    await expectOk(r, 'GET /api/scan')
    return r.json()
  } finally {
    t.cancel()
  }
}

export async function fetchStats(signal?: AbortSignal): Promise<StatsResponse> {
  const t = withDefaultTimeout(signal, STATS_TIMEOUT_MS)
  try {
    const r = await fetch('/api/stats', {
      headers: { Accept: 'application/json' },
      signal: t.signal,
    })
    await expectOk(r, 'GET /api/stats')
    return r.json()
  } finally {
    t.cancel()
  }
}

export async function fetchFile(rel: string, signal?: AbortSignal): Promise<Blob> {
  const r = await fetch(fileURL(rel), { signal })
  await expectOk(r, `GET ${fileURL(rel)}`)
  return r.blob()
}

export async function deleteFile(rel: string): Promise<void> {
  const r = await fetch(fileURL(rel), { method: 'DELETE' })
  await expectOk(r, `DELETE ${fileURL(rel)}`)
}

export async function moveFile(from: string, to: string): Promise<void> {
  const r = await fetch('/api/move', {
    method: 'POST',
    headers: JSON_HEADERS,
    body: JSON.stringify({ from, to }),
  })
  await expectOk(r, 'POST /api/move')
}

export async function moveBatch(
  pairs: ReadonlyArray<{ from: string; to: string }>
): Promise<void> {
  const r = await fetch('/api/move/batch', {
    method: 'POST',
    headers: JSON_HEADERS,
    body: JSON.stringify({ moves: pairs }),
  })
  await expectOk(r, 'POST /api/move/batch')
}

export type SaveOptions = {
  /** When true, allow overwriting an existing file at this path. */
  overwrite?: boolean
}

export async function saveFile(
  rel: string,
  body: Blob | ArrayBuffer | Uint8Array,
  opts: SaveOptions = {}
): Promise<{ path: string; size: number }> {
  const url = `/api/save/${encodePath(rel)}${opts.overwrite ? '?overwrite=1' : ''}`
  const init: RequestInit = { method: 'PUT', body: body as BodyInit }
  const r = await fetch(url, init)
  await expectOk(r, `PUT ${url}`)
  return r.json()
}
