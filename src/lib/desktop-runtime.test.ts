/** @vitest-environment happy-dom */
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  isWailsDesktop,
  openExternalURL,
  subscribeBeforeCloseFlush,
} from './desktop-runtime'

afterEach(() => {
  delete (window as Window & { runtime?: unknown }).runtime
})

describe('desktop-runtime', () => {
  it('returns false outside Wails desktop', () => {
    expect(isWailsDesktop()).toBe(false)
    expect(openExternalURL('https://example.com')).toBe(false)
  })

  it('routes external URLs through window.runtime.BrowserOpenURL in Wails', () => {
    const BrowserOpenURL = vi.fn()
    ;(window as Window & { runtime?: unknown }).runtime = { BrowserOpenURL }

    expect(isWailsDesktop()).toBe(true)
    expect(openExternalURL('https://github.com/georgebuilds/degu/releases')).toBe(true)
    expect(BrowserOpenURL).toHaveBeenCalledWith(
      'https://github.com/georgebuilds/degu/releases'
    )
  })

  it('flushes and emits degu:flushed when degu:before-close fires', async () => {
    let handler: (() => void) | null = null
    const off = vi.fn()
    const EventsOn = vi.fn((name: string, cb: () => void) => {
      if (name === 'degu:before-close') handler = cb
      return off
    })
    const EventsEmit = vi.fn()
    ;(window as Window & { runtime?: unknown }).runtime = {
      BrowserOpenURL: vi.fn(),
      EventsOn,
      EventsEmit,
    }

    const flush = vi.fn(async () => {})
    const unsub = subscribeBeforeCloseFlush(flush)
    expect(EventsOn).toHaveBeenCalledWith('degu:before-close', expect.any(Function))

    handler!()
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(flush).toHaveBeenCalledTimes(1)
    expect(EventsEmit).toHaveBeenCalledWith('degu:flushed')

    unsub()
    expect(off).toHaveBeenCalledTimes(1)
  })
})
