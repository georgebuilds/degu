import { describe, expect, it, vi } from 'vitest'
import { readFileHandleMetadata, readFileHandleSize } from './file-metadata'

describe('readFileHandleMetadata', () => {
  it('returns cached numeric size and lastModified without calling getFile()', async () => {
    const getFile = vi.fn(async () => {
      throw new Error('should not call getFile')
    })
    const fh = {
      kind: 'file',
      name: 'a.mp4',
      size: 1024,
      lastModified: 1700000000000,
      getFile,
    } as unknown as FileSystemFileHandle

    await expect(readFileHandleMetadata(fh)).resolves.toEqual({
      size: 1024,
      lastModified: 1700000000000,
    })
    expect(getFile).not.toHaveBeenCalled()
  })

  it('falls back to getFile() when cached properties are absent', async () => {
    const getFile = vi.fn(async () => ({
      size: 2048,
      lastModified: 123456,
    }))
    const fh = {
      kind: 'file',
      name: 'b.jpg',
      getFile,
    } as unknown as FileSystemFileHandle

    await expect(readFileHandleMetadata(fh)).resolves.toEqual({
      size: 2048,
      lastModified: 123456,
    })
    expect(getFile).toHaveBeenCalledTimes(1)
  })
})

describe('readFileHandleSize', () => {
  it('returns cached numeric size without calling getFile()', async () => {
    const getFile = vi.fn(async () => {
      throw new Error('should not call getFile')
    })
    const fh = {
      kind: 'file',
      name: 'c.mp4',
      size: 4096,
      getFile,
    } as unknown as FileSystemFileHandle

    await expect(readFileHandleSize(fh)).resolves.toBe(4096)
    expect(getFile).not.toHaveBeenCalled()
  })

  it('falls back to getFile() when size is not cached', async () => {
    const getFile = vi.fn(async () => ({ size: 512 }))
    const fh = {
      kind: 'file',
      name: 'd.png',
      getFile,
    } as unknown as FileSystemFileHandle

    await expect(readFileHandleSize(fh)).resolves.toBe(512)
    expect(getFile).toHaveBeenCalledTimes(1)
  })
})
