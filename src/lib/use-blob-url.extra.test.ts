/** @vitest-environment happy-dom */
import { render, cleanup, waitFor } from '@testing-library/preact'
import { h } from 'preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setMediaBaseURL } from './api-client'
import { useFileBlobURL } from './use-blob-url'

let lastState: { url: string | null; error: string | null } = {
  url: null,
  error: null,
}

function Probe({ handle }: { handle: FileSystemFileHandle }) {
  lastState = useFileBlobURL(handle)
  return null
}

beforeEach(() => {
  lastState = { url: null, error: null }
  vi.stubGlobal('URL', {
    ...URL,
    createObjectURL: vi.fn(() => 'blob:fake-url'),
    revokeObjectURL: vi.fn(),
  })
})

afterEach(() => {
  cleanup()
  setMediaBaseURL(null)
  vi.unstubAllGlobals()
})

describe('useFileBlobURL error path', () => {
  it('exposes the Error message when getFile() rejects', async () => {
    const handle = {
      getFile: vi.fn(async () => {
        throw new Error('file moved')
      }),
    } as unknown as FileSystemFileHandle

    render(h(Probe, { handle }))
    await waitFor(() => {
      expect(lastState.error).toBe('file moved')
    })
    expect(lastState.url).toBeNull()
  })

  it('falls back to a default message for non-Error rejections', async () => {
    const handle = {
      getFile: vi.fn(async () => {
        throw 'oops'
      }),
    } as unknown as FileSystemFileHandle

    render(h(Probe, { handle }))
    await waitFor(() => {
      expect(lastState.error).toBe('Could not read file')
    })
    expect(lastState.url).toBeNull()
  })

  it('resolves to a blob URL on success', async () => {
    const handle = {
      getFile: vi.fn(async () => new Blob(['x'])),
    } as unknown as FileSystemFileHandle

    render(h(Probe, { handle }))
    await waitFor(() => {
      expect(lastState.url).toBe('blob:fake-url')
    })
    expect(lastState.error).toBeNull()
  })

  it('streams directly via handle.url() without calling getFile() for HTTP handles', () => {
    const getFile = vi.fn(async () => new Blob(['x']))
    const handle = {
      getFile,
      url: () => '/api/file/videos/clip.mp4',
      lastModified: 1700000000000,
      size: 4096,
    } as unknown as FileSystemFileHandle

    render(h(Probe, { handle }))
    expect(lastState.url).toBe('/api/file/videos/clip.mp4?v=1700000000000-4096')
    expect(lastState.error).toBeNull()
    expect(getFile).not.toHaveBeenCalled()
  })

  it('prefixes handle.url() with mediaBaseURL when configured', () => {
    setMediaBaseURL('http://127.0.0.1:54321/tok123/')
    const handle = {
      getFile: vi.fn(),
      url: () => '/api/file/videos/clip.mp4',
      lastModified: 100,
      size: 200,
    } as unknown as FileSystemFileHandle

    render(h(Probe, { handle }))
    expect(lastState.url).toBe('http://127.0.0.1:54321/tok123/api/file/videos/clip.mp4?v=100-200')
    expect(lastState.error).toBeNull()
  })
})
