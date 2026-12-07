import { afterEach, describe, expect, it, vi } from 'vitest'
import { generateUUID } from './uuid'

const UUID_V4_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

describe('generateUUID', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('uses crypto.randomUUID when available', () => {
    const randomUUID = vi.fn(() => '11111111-2222-4333-8444-555555555555')
    vi.stubGlobal('crypto', { randomUUID })
    expect(generateUUID()).toBe('11111111-2222-4333-8444-555555555555')
    expect(randomUUID).toHaveBeenCalledTimes(1)
  })

  it('falls back to crypto.getRandomValues when randomUUID is absent (non-secure context)', () => {
    const getRandomValues = vi.fn((arr: Uint8Array) => {
      for (let i = 0; i < arr.length; i++) arr[i] = (i * 17) & 0xff
      return arr
    })
    vi.stubGlobal('crypto', { getRandomValues })

    const id = generateUUID()
    expect(getRandomValues).toHaveBeenCalledTimes(1)
    expect(id).toMatch(UUID_V4_RE)
  })

  it('falls back cleanly when crypto is completely unavailable', () => {
    vi.stubGlobal('crypto', undefined)
    const a = generateUUID()
    const b = generateUUID()
    expect(a).toMatch(UUID_V4_RE)
    expect(b).toMatch(UUID_V4_RE)
    expect(a).not.toBe(b)
  })
})
