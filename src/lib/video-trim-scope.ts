/**
 * Product scope for in-browser trim (ffmpeg.wasm).
 *
 * - **New file only:** export writes a new file (Save As / sibling); we do not replace or delete the source.
 * - **Stream copy:** `-c copy` for speed; cuts align to keyframes (may differ slightly from loop bounds).
 * - **Size limit:** refuse inputs larger than this to reduce OOM risk in WASM.
 */

/** Must match the installed `@ffmpeg/core-mt` version in package.json. */
export const FFMPEG_CORE_MT_VERSION = '0.12.10'

/**
 * Expected lowercase hex SHA-256 digests for `@ffmpeg/core-mt@0.12.10` ESM
 * assets. Verified before executing any remote fallback bytes in standalone
 * single-file FSA mode; desktop/server mode serves these same files locally
 * from the embedded Go binary at `/ffmpeg/*`.
 */
export const FFMPEG_CORE_MT_SHA256 = {
  'ffmpeg-core.js':
    '270a2e6ff945e173238610669a3f7132df5f9c52698a9bf708cf5c2ab6bda0de',
  'ffmpeg-core.wasm':
    'be2c97605366b78f3f13e21b52e81a55a79e1f29c133b03a68ec187b1a2ec41a',
  'ffmpeg-core.worker.js':
    'f77898d631dc010b45c29c23cb4379c611a7d7b131bf591d08a656bb729a4ca3',
} as const

export type FFmpegCoreAssetName = keyof typeof FFMPEG_CORE_MT_SHA256

/** ~512 MiB — ffmpeg holds a copy in MEMFS; keep a conservative cap. */
export const MAX_TRIM_INPUT_BYTES = 512 * 1024 * 1024
