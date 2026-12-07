import { describe, expect, it } from 'vitest'
import {
  FFMPEG_CORE_MT_SHA256,
  FFMPEG_CORE_MT_VERSION,
  MAX_TRIM_INPUT_BYTES,
} from './video-trim-scope.ts'

describe('video-trim-scope', () => {
  it('exports a pinned ffmpeg core version string', () => {
    expect(FFMPEG_CORE_MT_VERSION).toMatch(/^\d+\.\d+\.\d+$/)
  })

  it('sets max trim input to 512 MiB', () => {
    expect(MAX_TRIM_INPUT_BYTES).toBe(512 * 1024 * 1024)
  })

  it('pins 64-char hex SHA-256 digests for all @ffmpeg/core-mt assets', () => {
    expect(Object.keys(FFMPEG_CORE_MT_SHA256).sort()).toEqual([
      'ffmpeg-core.js',
      'ffmpeg-core.wasm',
      'ffmpeg-core.worker.js',
    ])
    for (const digest of Object.values(FFMPEG_CORE_MT_SHA256)) {
      expect(digest).toMatch(/^[0-9a-f]{64}$/)
    }
  })
})
