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
export const FFMPEG_CORE_VERSION = '0.13.0'

/**
 * Expected lowercase hex SHA-256 digests for the pinned `@ffmpeg/core` ESM
 * assets. Verified before executing any remote fallback bytes in standalone
 * single-file FSA mode; desktop/server mode serves these same files locally
 * from the embedded Go binary at `/ffmpeg/*`.
 */
export const FFMPEG_CORE_SHA256 = {
  'ffmpeg-core.js':
    '3768cf6956aed622263e073851e8fbda70fc18edf6b4daa66d04ae55ed262b5f',
  'ffmpeg-core.wasm':
    '835a6df221f059011db44c2d3a77bdfc3028518e505e9deb05c380ccc6fd5996',
} as const

export type FFmpegCoreAssetName = keyof typeof FFMPEG_CORE_SHA256

/** ~512 MiB — ffmpeg holds a copy in MEMFS; keep a conservative cap. */
export const MAX_TRIM_INPUT_BYTES = 512 * 1024 * 1024
