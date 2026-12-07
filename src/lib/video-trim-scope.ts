/**
 * Product scope for in-browser trim (ffmpeg.wasm).
 *
 * - **New file only:** export writes a new file (Save As / sibling); we do not replace or delete the source.
 * - **Stream copy:** `-c copy` for speed; cuts align to keyframes (may differ slightly from loop bounds).
 * - **Size limit:** refuse inputs larger than this to reduce OOM risk in WASM.
 * - **Single-threaded core:** `@ffmpeg/core` runs without `SharedArrayBuffer` or cross-origin isolation,
 *   so trim and metadata scrub work identically in Wails desktop webviews (`wails://wails/`), Safari,
 *   Firefox, and standalone FSA mode.
 */

/** Must match the installed `@ffmpeg/core` version in package.json. */
export const FFMPEG_CORE_VERSION = '0.12.10'

/**
 * Expected lowercase hex SHA-256 digests for `@ffmpeg/core@0.12.10` ESM
 * assets. Verified before executing any remote fallback bytes in standalone
 * single-file FSA mode; desktop/server mode serves these same files locally
 * from the embedded Go binary at `/ffmpeg/*`.
 */
export const FFMPEG_CORE_SHA256 = {
  'ffmpeg-core.js':
    '67a48f11645f85439f3fde4f2119042c16b374b910206b7a7a24f342e28dcae3',
  'ffmpeg-core.wasm':
    '9f57947a5bd530d8f00c5b3f2cb2a3492faa7e5d823315342d6a8656d0a6b7b7',
} as const

export type FFmpegCoreAssetName = keyof typeof FFMPEG_CORE_SHA256

/** ~512 MiB — ffmpeg holds a copy in MEMFS; keep a conservative cap. */
export const MAX_TRIM_INPUT_BYTES = 512 * 1024 * 1024
