import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import {
  FFMPEG_CORE_SHA256,
  MAX_TRIM_INPUT_BYTES,
  type FFmpegCoreAssetName,
} from './video-trim-scope.ts'
import { clearActiveDriver, setActiveDriver } from './storage-driver.ts'

vi.mock('@ffmpeg/ffmpeg/worker?worker&inline', () => ({
  default: class MockWorker {},
}))

// ─── Mock: @ffmpeg/util ───────────────────────────────────────────────────────
vi.mock('@ffmpeg/util', () => ({
  fetchFile: vi.fn(async (file: File) => new Uint8Array(file.size)),
}))

// ─── Mock: @ffmpeg/ffmpeg ─────────────────────────────────────────────────────
// The module is imported dynamically inside getLoadedFFmpeg, so we need to
// stub it before the first call. vi.mock is hoisted automatically.

const mockOn = vi.fn()
const mockOff = vi.fn()
const mockWriteFile = vi.fn(async () => {})
const mockExec = vi.fn(async () => 0)
const mockReadFile = vi.fn(async () => new Uint8Array([1, 2, 3, 4]))
const mockDeleteFile = vi.fn(async () => {})
const mockTerminate = vi.fn()

// We track `loaded` as a plain property so tests can flip it.
let mockLoaded = false

const mockFFmpegInstance = {
  get loaded() {
    return mockLoaded
  },
  on: mockOn,
  off: mockOff,
  load: vi.fn(async () => {
    mockLoaded = true
  }),
  writeFile: mockWriteFile,
  exec: mockExec,
  readFile: mockReadFile,
  deleteFile: mockDeleteFile,
  terminate: mockTerminate,
}

vi.mock('@ffmpeg/ffmpeg', () => {
  // We need a real constructor function (not an arrow fn) so `new FFmpeg()`
  // works. It just returns the shared mock instance.
  function FFmpegMock(this: unknown) {
    return mockFFmpegInstance
  }
  return { FFmpeg: FFmpegMock }
})

// Import under test *after* mocks are registered.
import {
  CDN_FFMPEG_BASE,
  LOCAL_FFMPEG_BASE,
  loadFFmpegCoreAssetURLs,
  trimVideoStreamCopy,
  terminateFFmpeg,
  type TrimProgress,
} from './ffmpeg-trim.ts'

// ─── Helpers ──────────────────────────────────────────────────────────────────

function makeFile(name: string, sizeBytes: number, type = 'video/mp4'): File {
  const buf = new Uint8Array(sizeBytes)
  return new File([buf], name, { type })
}

const mockFetch = vi.fn<typeof fetch>()
const originalFetch = globalThis.fetch
const originalCreateObjectURL = URL.createObjectURL
const originalRevokeObjectURL = URL.revokeObjectURL
let blobSeq = 0

function makeAssetResponse(body: Uint8Array, contentType: string, status = 200): Response {
  const copy = new Uint8Array(body.byteLength)
  copy.set(body)
  return new Response(copy, {
    status,
    headers: { 'Content-Type': contentType },
  })
}

beforeEach(() => {
  // Reset every mock call history and restore defaults.
  vi.clearAllMocks()
  blobSeq = 0

  // Default fetch mock serves local `/ffmpeg/*` assets cleanly offline.
  mockFetch.mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.startsWith(`${LOCAL_FFMPEG_BASE}/`)) {
      const ct = url.endsWith('.wasm') ? 'application/wasm' : 'text/javascript'
      return makeAssetResponse(new Uint8Array([1, 2, 3]), ct)
    }
    return new Response('not found', { status: 404 })
  })
  globalThis.fetch = mockFetch
  URL.createObjectURL = vi.fn(() => `blob:mock-${String(++blobSeq)}`)
  URL.revokeObjectURL = vi.fn()

  // Re-wire load to flip loaded=true on the shared instance.
  mockFFmpegInstance.load.mockImplementation(async () => {
    mockLoaded = true
  })
  mockLoaded = false

  mockExec.mockResolvedValue(0)
  mockReadFile.mockResolvedValue(new Uint8Array([1, 2, 3, 4]))
  mockDeleteFile.mockResolvedValue(undefined)
  mockWriteFile.mockResolvedValue(undefined)

  // Each test starts with a fresh singleton by calling terminateFFmpeg().
  terminateFFmpeg()
  mockTerminate.mockClear()
})

afterEach(() => {
  clearActiveDriver()
  globalThis.fetch = originalFetch
  URL.createObjectURL = originalCreateObjectURL
  URL.revokeObjectURL = originalRevokeObjectURL
  vi.unstubAllGlobals()
})

// ─── trimVideoStreamCopy ──────────────────────────────────────────────────────

describe('trimVideoStreamCopy', () => {
  describe('argument validation', () => {
    it('throws when file exceeds MAX_TRIM_INPUT_BYTES', async () => {
      const file = makeFile('big.mp4', 0)
      Object.defineProperty(file, 'size', { value: MAX_TRIM_INPUT_BYTES + 1 })
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 10 })
      ).rejects.toThrow(/too large/i)
    })

    it('throws for zero-length trim (start === end)', async () => {
      const file = makeFile('video.mp4', 1024)
      await expect(
        trimVideoStreamCopy({ file, startSec: 5, endSec: 5 })
      ).rejects.toThrow(/Invalid trim range/i)
    })

    it('throws when duration is below 40 ms threshold', async () => {
      const file = makeFile('video.mp4', 1024)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 0.03 })
      ).rejects.toThrow(/Invalid trim range/i)
    })

    it('throws for non-finite start or end', async () => {
      const file = makeFile('video.mp4', 1024)
      await expect(
        trimVideoStreamCopy({ file, startSec: Infinity, endSec: 10 })
      ).rejects.toThrow(/Invalid trim range/i)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: NaN })
      ).rejects.toThrow(/Invalid trim range/i)
    })
  })

  describe('success path', () => {
    it('returns a Uint8Array on success', async () => {
      const file = makeFile('clip.mp4', 512)
      const result = await trimVideoStreamCopy({
        file,
        startSec: 0,
        endSec: 10,
      })
      expect(result).toBeInstanceOf(Uint8Array)
    })

    it('passes correct -ss, -t, -c copy args to ffmpeg.exec', async () => {
      const file = makeFile('clip.mp4', 512)
      await trimVideoStreamCopy({ file, startSec: 2, endSec: 7 })

      expect(mockExec).toHaveBeenCalledOnce()
      const [args] = mockExec.mock.calls[0] as unknown as [string[]]
      expect(args).toContain('-ss')
      expect(args[args.indexOf('-ss') + 1]).toBe('2')
      expect(args).toContain('-t')
      expect(args[args.indexOf('-t') + 1]).toBe('5')
      expect(args).toContain('-c')
      expect(args[args.indexOf('-c') + 1]).toBe('copy')
    })

    it('names the input file using the original extension', async () => {
      const file = makeFile('myclip.webm', 512, 'video/webm')
      await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })

      expect(mockWriteFile).toHaveBeenCalledOnce()
      const [inputName] = mockWriteFile.mock.calls[0] as unknown as [string, unknown]
      expect(inputName).toMatch(/\.webm$/)
    })

    it('falls back to .mp4 extension when filename has no dot', async () => {
      const file = makeFile('nodot', 512)
      await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })

      const [inputName] = mockWriteFile.mock.calls[0] as unknown as [string, unknown]
      expect(inputName).toMatch(/\.mp4$/)
    })

    it('normalises reversed start/end (start > end)', async () => {
      const file = makeFile('clip.mp4', 512)
      await trimVideoStreamCopy({ file, startSec: 10, endSec: 2 })

      const [args] = mockExec.mock.calls[0] as unknown as [string[]]
      // The earlier timestamp (2) becomes -ss and duration is 8.
      expect(args[args.indexOf('-ss') + 1]).toBe('2')
      expect(args[args.indexOf('-t') + 1]).toBe('8')
    })

    it('cleans up virtual FS files after a successful run', async () => {
      const file = makeFile('clip.mp4', 512)
      await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      expect(mockDeleteFile).toHaveBeenCalledTimes(2)
    })

    it('fires onProgress callbacks from ffmpeg progress events', async () => {
      // Capture the handler registered via ffmpeg.on('progress', …)
      let capturedHandler: ((e: { progress: number }) => void) | null = null
      mockOn.mockImplementation((_event: string, handler: (e: { progress: number }) => void) => {
        capturedHandler = handler
      })

      const file = makeFile('clip.mp4', 512)
      const onProgress: TrimProgress = vi.fn()

      // Intercept exec to fire a progress event mid-execution.
      mockExec.mockImplementation(async () => {
        capturedHandler?.({ progress: 0.5 })
        return 0
      })

      await trimVideoStreamCopy({ file, startSec: 0, endSec: 5, onProgress })

      expect(mockOn).toHaveBeenCalledWith('progress', expect.any(Function))
      expect(mockOff).toHaveBeenCalledWith('progress', expect.any(Function))
      expect(onProgress).toHaveBeenCalledWith(0.5)
    })

    it('does not register progress listeners when onProgress is omitted', async () => {
      const file = makeFile('clip.mp4', 512)
      await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      expect(mockOn).not.toHaveBeenCalled()
    })
  })

  describe('error paths', () => {
    it('throws when ffmpeg.exec returns a non-zero exit code', async () => {
      mockExec.mockResolvedValue(1)
      const file = makeFile('clip.mp4', 512)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      ).rejects.toThrow(/ffmpeg failed/i)
    })

    it('throws when readFile returns a non-Uint8Array value', async () => {
      mockReadFile.mockResolvedValue('unexpected string' as unknown as Uint8Array<ArrayBuffer>)
      const file = makeFile('clip.mp4', 512)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      ).rejects.toThrow(/Unexpected ffmpeg output/i)
    })

    it('still cleans up FS files even when exec throws', async () => {
      mockExec.mockRejectedValue(new Error('worker crash'))
      const file = makeFile('clip.mp4', 512)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      ).rejects.toThrow('worker crash')
      // loaded is true (mock didn't flip it back), so deleteFile should run.
      expect(mockDeleteFile).toHaveBeenCalledTimes(2)
    })

    it('skips FS cleanup when ffmpeg is no longer loaded', async () => {
      // Simulate ffmpeg.loaded becoming false mid-run (e.g. aborted).
      mockExec.mockImplementation(async () => {
        mockLoaded = false
        return 1
      })
      const file = makeFile('clip.mp4', 512)
      await expect(
        trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
      ).rejects.toThrow()
      expect(mockDeleteFile).not.toHaveBeenCalled()
    })
  })

  describe('AbortSignal support', () => {
    it('propagates the signal to ffmpeg.load, writeFile, exec, and readFile', async () => {
      const controller = new AbortController()
      const file = makeFile('clip.mp4', 512)
      await trimVideoStreamCopy({
        file,
        startSec: 0,
        endSec: 5,
        signal: controller.signal,
      })
      // Loading also has a private abort controller for explicit termination.
      expect(mockFFmpegInstance.load).toHaveBeenCalledWith(
        expect.any(Object),
        { signal: expect.any(AbortSignal) }
      )
      expect(mockWriteFile).toHaveBeenCalledWith(
        expect.any(String),
        expect.anything(),
        { signal: controller.signal }
      )
      expect(mockExec).toHaveBeenCalledWith(
        expect.any(Array),
        undefined,
        { signal: controller.signal }
      )
      expect(mockReadFile).toHaveBeenCalledWith(
        expect.any(String),
        undefined,
        { signal: controller.signal }
      )
    })
  })
})

// ─── terminateFFmpeg ──────────────────────────────────────────────────────────

describe('terminateFFmpeg', () => {
  it('can be called safely when ffmpeg was never loaded', () => {
    // terminateFFmpeg already called in beforeEach; calling again must not throw.
    expect(() => terminateFFmpeg()).not.toThrow()
  })

  it('calls terminate() on the loaded instance', async () => {
    // Load an instance first.
    const file = makeFile('clip.mp4', 512)
    await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })

    terminateFFmpeg()
    expect(mockTerminate).toHaveBeenCalledOnce()
  })

  it('resets the singleton so the next call re-loads', async () => {
    const file = makeFile('clip.mp4', 512)
    await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })

    const loadCallsAfterFirst = mockFFmpegInstance.load.mock.calls.length

    terminateFFmpeg()
    mockLoaded = false

    await trimVideoStreamCopy({ file, startSec: 0, endSec: 5 })
    expect(mockFFmpegInstance.load.mock.calls.length).toBe(loadCallsAfterFirst + 1)
  })

  it('cleans up a failed worker load and permits a fresh load', async () => {
    mockFFmpegInstance.load.mockRejectedValueOnce(new Error('worker failed'))
    const options = { file: makeFile('clip.mp4', 512), startSec: 0, endSec: 5 }
    await expect(trimVideoStreamCopy(options)).rejects.toThrow('worker failed')
    expect(mockTerminate).toHaveBeenCalledOnce()
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(2)
    await expect(trimVideoStreamCopy(options)).resolves.toBeInstanceOf(Uint8Array)
    expect(mockFFmpegInstance.load).toHaveBeenCalledTimes(2)
  })
})

// ─── offline local loading & SRI-verified CDN fallback ────────────────────────

describe('loadFFmpegCoreAssetURLs', () => {
  it('reports missing HTTP-mode assets without a CDN request or an orphaned Blob URL', async () => {
    setActiveDriver({
      kind: 'http',
      capabilities: {},
      rootName: 'media',
      rootHandle: {} as FileSystemDirectoryHandle,
      loadTags: vi.fn(),
      saveTags: vi.fn(),
    })
    mockFetch.mockResolvedValueOnce(new Response('missing core', { status: 404 }))
    await expect(loadFFmpegCoreAssetURLs()).rejects.toThrow('HTTP 404')
    expect(mockFetch.mock.calls.map(call => String(call[0]))).toEqual([
      `${LOCAL_FFMPEG_BASE}/ffmpeg-core.js`,
      `${LOCAL_FFMPEG_BASE}/ffmpeg-core.wasm`,
    ])
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })
  it('loads single-threaded @ffmpeg/core locally from /ffmpeg/* without calling jsDelivr', async () => {
    const result = await loadFFmpegCoreAssetURLs()
    expect(result.source).toBe('local')
    expect(result.coreURL).toMatch(/^blob:/)
    expect(result.wasmURL).toMatch(/^blob:/)
    expect('workerURL' in result).toBe(false)

    const fetchedURLs = mockFetch.mock.calls.map(c => String(c[0]))
    expect(fetchedURLs).toEqual([
      `${LOCAL_FFMPEG_BASE}/ffmpeg-core.js`,
      `${LOCAL_FFMPEG_BASE}/ffmpeg-core.wasm`,
    ])
    expect(fetchedURLs.some(u => u.includes('cdn.jsdelivr.net'))).toBe(false)
  })

  it('falls back to SHA-256-verified CDN assets when local /ffmpeg/* is absent (FSA mode)', async () => {
    const hexToBuffer = (hex: string): ArrayBuffer => {
      const out = new Uint8Array(hex.length / 2)
      for (let i = 0; i < out.length; i++) {
        out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16)
      }
      return out.buffer
    }

    const assetPayloads: Record<FFmpegCoreAssetName, Uint8Array> = {
      'ffmpeg-core.js': new Uint8Array([10]),
      'ffmpeg-core.wasm': new Uint8Array([20]),
    }

    const digestSpy = vi
      .spyOn(globalThis.crypto.subtle, 'digest')
      .mockImplementation(async (_algo, data) => {
        const bytes = new Uint8Array(data as ArrayBuffer)
        if (bytes[0] === 10) return hexToBuffer(FFMPEG_CORE_SHA256['ffmpeg-core.js'])
        if (bytes[0] === 20) return hexToBuffer(FFMPEG_CORE_SHA256['ffmpeg-core.wasm'])
        return new Uint8Array(32).buffer
      })

    mockFetch.mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.startsWith(`${LOCAL_FFMPEG_BASE}/`)) {
        return new Response('not found', { status: 404 })
      }
      if (url.startsWith(`${CDN_FFMPEG_BASE}/`)) {
        const asset = url.slice(`${CDN_FFMPEG_BASE}/`.length) as FFmpegCoreAssetName
        const ct = asset.endsWith('.wasm') ? 'application/wasm' : 'text/javascript'
        return makeAssetResponse(assetPayloads[asset], ct)
      }
      return new Response('not found', { status: 404 })
    })

    try {
      const result = await loadFFmpegCoreAssetURLs()
      expect(result.source).toBe('cdn-verified')
      expect(result.coreURL).toMatch(/^blob:/)
      expect(result.wasmURL).toMatch(/^blob:/)
      expect(digestSpy).toHaveBeenCalledTimes(2)
    } finally {
      digestSpy.mockRestore()
    }
  })

  it('rejects tampered CDN bytes that fail SHA-256 integrity verification', async () => {
    mockFetch.mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.startsWith(`${LOCAL_FFMPEG_BASE}/`)) {
        return new Response('<html>SPA fallback</html>', {
          status: 200,
          headers: { 'Content-Type': 'text/html; charset=utf-8' },
        })
      }
      return makeAssetResponse(new TextEncoder().encode('alert("pwned")'), 'text/javascript')
    })

    await expect(loadFFmpegCoreAssetURLs()).rejects.toThrow(/Integrity check failed/i)
    expect(mockFFmpegInstance.load).not.toHaveBeenCalled()
  })

  it('skips local fetch on file: protocol and verifies CDN digests', async () => {
    vi.stubGlobal('location', { protocol: 'file:' })
    mockFetch.mockImplementation(async () =>
      makeAssetResponse(new Uint8Array([0xde, 0xad]), 'text/javascript')
    )

    await expect(loadFFmpegCoreAssetURLs()).rejects.toThrow(/Integrity check failed/i)
    const fetchedURLs = mockFetch.mock.calls.map(c => String(c[0]))
    expect(fetchedURLs.every(u => u.startsWith(`${CDN_FFMPEG_BASE}/`))).toBe(true)
  })
})
