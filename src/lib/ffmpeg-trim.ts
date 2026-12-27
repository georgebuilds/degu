import {
  FFMPEG_CORE_SHA256,
  FFMPEG_CORE_VERSION,
  MAX_TRIM_INPUT_BYTES,
  type FFmpegCoreAssetName,
} from './video-trim-scope.ts'
import type { FFmpeg, ProgressEventCallback } from '@ffmpeg/ffmpeg'
import InlineFFmpegWorker from '@ffmpeg/ffmpeg/worker?worker&inline'
import { getActiveDriverOrNull } from './storage-driver.ts'

export const LOCAL_FFMPEG_BASE = '/ffmpeg'
export const CDN_FFMPEG_BASE = `https://cdn.jsdelivr.net/npm/@ffmpeg/core@${FFMPEG_CORE_VERSION}/dist/esm`

let ffmpegInstance: FFmpeg | null = null
let loadPromise: Promise<FFmpeg> | null = null
let loadController: AbortController | null = null

export function terminateFFmpeg(): void {
  loadController?.abort()
  loadController = null
  ffmpegInstance?.terminate()
  ffmpegInstance = null
  loadPromise = null
}

function bytesToHex(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf)
  let out = ''
  for (let i = 0; i < bytes.length; i++) {
    out += bytes[i]!.toString(16).padStart(2, '0')
  }
  return out
}

async function verifyAssetDigest(
  asset: FFmpegCoreAssetName,
  bytes: ArrayBuffer,
  sourceLabel: string
): Promise<void> {
  const subtle = globalThis.crypto?.subtle
  if (!subtle) {
    throw new Error(
      `Cannot verify SHA-256 integrity for ${asset} from ${sourceLabel}: WebCrypto subtle API is unavailable.`
    )
  }
  const actual = bytesToHex(await subtle.digest('SHA-256', bytes))
  const expected = FFMPEG_CORE_SHA256[asset]
  if (actual !== expected) {
    throw new Error(
      `Integrity check failed for ${asset} from ${sourceLabel}: expected SHA-256 ${expected}, got ${actual}.`
    )
  }
}

function canFetchLocalAssets(): boolean {
  if (typeof location === 'undefined') return true
  return location.protocol !== 'file:'
}

async function fetchAsset(
  url: string,
  asset: FFmpegCoreAssetName,
  verifyDigest: boolean,
  signal?: AbortSignal
): Promise<ArrayBuffer> {
  const res = await fetch(url, { signal })
  if (!res.ok) {
    throw new Error(`HTTP ${String(res.status)} fetching ${url}`)
  }
  const ct = (res.headers.get('content-type') ?? '').toLowerCase()
  if (ct.includes('text/html')) {
    throw new Error(`Unexpected HTML response for ${url}`)
  }
  const bytes = await res.arrayBuffer()
  if (verifyDigest) {
    await verifyAssetDigest(asset, bytes, url)
  }
  return bytes
}

async function fetchCoreAssets(base: string, verify: boolean, signal?: AbortSignal) {
  const [js, wasm] = await Promise.all([
    fetchAsset(`${base}/ffmpeg-core.js`, 'ffmpeg-core.js', verify, signal),
    fetchAsset(`${base}/ffmpeg-core.wasm`, 'ffmpeg-core.wasm', verify, signal),
  ])
  if (signal?.aborted) throw signal.reason
  const coreURL = URL.createObjectURL(new Blob([js], { type: 'text/javascript' }))
  try {
    const wasmURL = URL.createObjectURL(new Blob([wasm], { type: 'application/wasm' }))
    return { coreURL, wasmURL }
  } catch (err) {
    URL.revokeObjectURL(coreURL)
    throw err
  }
}

/**
 * Load single-threaded `@ffmpeg/core` assets locally from the embedded Go
 * server / Vite dev server (`/ffmpeg/*`) so desktop and server modes run 100%
 * offline without requiring `SharedArrayBuffer` or cross-origin isolation.
 *
 * In standalone single-file FSA mode (`dist/index.html` opened without sibling
 * `/ffmpeg/*` assets, e.g. `file:` or a static single-file host), falls back to
 * jsDelivr only after verifying each file's cryptographic SHA-256 digest
 * against `FFMPEG_CORE_SHA256`.
 */
export async function loadFFmpegCoreAssetURLs(signal?: AbortSignal): Promise<{
  coreURL: string
  wasmURL: string
  source: 'local' | 'cdn-verified'
}> {
  if (canFetchLocalAssets()) {
    try {
      return { ...await fetchCoreAssets(LOCAL_FFMPEG_BASE, false, signal), source: 'local' }
    } catch (err) {
      if (signal?.aborted || getActiveDriverOrNull()?.kind === 'http') throw err
    }
  }
  return { ...await fetchCoreAssets(CDN_FFMPEG_BASE, true, signal), source: 'cdn-verified' }
}

/**
 * Lazy-load the shared ffmpeg-core instance.
 *
 * Exported so other callers (scrub-metadata) reuse the same worker/wasm
 * download rather than loading a second copy.
 */
export async function getLoadedFFmpeg(signal?: AbortSignal): Promise<FFmpeg> {
  if (signal?.aborted) throw signal.reason
  if (ffmpegInstance?.loaded) return ffmpegInstance
  if (!loadPromise) {
    const controller = new AbortController()
    const abort = () => controller.abort(signal?.reason)
    signal?.addEventListener('abort', abort, { once: true })
    loadController = controller
    loadPromise = (async () => {
      let ffmpeg: FFmpeg | undefined
      let assets: Awaited<ReturnType<typeof loadFFmpegCoreAssetURLs>> | undefined
      try {
        const { FFmpeg } = await import('@ffmpeg/ffmpeg')
        // Vite bundles the worker's sibling imports into the single-file app.
        ffmpeg = new (class extends FFmpeg {
          protected override createWorker(): Worker {
            return new InlineFFmpegWorker()
          }
        })()
        assets = await loadFFmpegCoreAssetURLs(controller.signal)
        if (controller.signal.aborted) throw controller.signal.reason
        const { coreURL, wasmURL } = assets
        await ffmpeg.load(
          { coreURL, wasmURL },
          { signal: controller.signal }
        )
        if (controller.signal.aborted) throw controller.signal.reason
        ffmpegInstance = ffmpeg
        return ffmpeg
      } catch (e) {
        ffmpeg?.terminate()
        throw e
      } finally {
        if (assets) {
          URL.revokeObjectURL(assets.coreURL)
          URL.revokeObjectURL(assets.wasmURL)
        }
        signal?.removeEventListener('abort', abort)
        if (loadController === controller) {
          loadController = null
          loadPromise = null
        }
      }
    })()
  }
  return loadPromise
}

export type TrimProgress = (ratio: number) => void

/**
 * Trim using stream copy (`-c copy`). Fast; cut points snap to keyframes.
 * Caller must ensure `file.size <= MAX_TRIM_INPUT_BYTES`.
 */
export async function trimVideoStreamCopy(options: {
  file: File
  startSec: number
  endSec: number
  onProgress?: TrimProgress
  signal?: AbortSignal
}): Promise<Uint8Array> {
  const { file, startSec, endSec, onProgress, signal } = options
  if (file.size > MAX_TRIM_INPUT_BYTES) {
    throw new Error(
      `File is too large to trim in the browser (max ${MAX_TRIM_INPUT_BYTES / (1024 * 1024)} MB).`
    )
  }
  let a = startSec
  let b = endSec
  if (a > b) [a, b] = [b, a]
  const duration = b - a
  if (!Number.isFinite(duration) || duration <= 0.04) {
    throw new Error('Invalid trim range.')
  }

  const dot = file.name.lastIndexOf('.')
  const ext = dot >= 0 ? file.name.slice(dot) : '.mp4'
  const tag = Math.random().toString(36).slice(2, 10)
  const inputName = `trim_in_${tag}${ext}`
  const outputName = `trim_out_${tag}${ext}`

  const ffmpeg = await getLoadedFFmpeg(signal)

  const onFfmpegProgress: ProgressEventCallback = ({ progress }) => {
    if (typeof progress === 'number' && onProgress) onProgress(progress)
  }
  if (onProgress) ffmpeg.on('progress', onFfmpegProgress)

  const { fetchFile } = await import('@ffmpeg/util')
  try {
    await ffmpeg.writeFile(inputName, await fetchFile(file), { signal })
    const code = await ffmpeg.exec(
      [
        '-ss',
        String(a),
        '-i',
        inputName,
        '-t',
        String(duration),
        '-c',
        'copy',
        '-avoid_negative_ts',
        'make_zero',
        outputName,
      ],
      undefined,
      { signal }
    )
    if (code !== 0) {
      throw new Error(`ffmpeg failed (exit ${String(code)})`)
    }
    const data = await ffmpeg.readFile(outputName, undefined, { signal })
    if (data instanceof Uint8Array) {
      if (data.byteLength === 0) throw new Error('ffmpeg produced empty output')
      return data
    }
    throw new Error('Unexpected ffmpeg output')
  } finally {
    if (onProgress) ffmpeg.off('progress', onFfmpegProgress)
    // terminateFFmpeg() flips `loaded` to false and kills the worker, so the
    // virtual FS is gone; skip deletes in that case.
    if (ffmpeg.loaded) {
      await ffmpeg.deleteFile(inputName).catch(() => {})
      await ffmpeg.deleteFile(outputName).catch(() => {})
    }
  }
}
