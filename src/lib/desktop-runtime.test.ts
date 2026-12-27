/** @vitest-environment happy-dom */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Browser, Events } from '@wailsio/runtime'
import { isWailsDesktop, openExternalURL, subscribeBeforeCloseFlush } from './desktop-runtime'

vi.mock('@wailsio/runtime', () => ({
  Browser: { OpenURL: vi.fn(async () => {}) },
  Events: { On: vi.fn(), Emit: vi.fn(async () => false) },
}))

beforeEach(() => {
  vi.clearAllMocks()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function activateDesktop() {
  vi.stubGlobal('_wails', { environment: { OS: 'linux' } })
}

describe('desktop-runtime', () => {
  it('leaves links and events to the browser outside the desktop app', () => {
    expect(isWailsDesktop()).toBe(false)
    expect(openExternalURL('https://example.com')).toBe(false)
    subscribeBeforeCloseFlush(vi.fn())()
    expect(Browser.OpenURL).not.toHaveBeenCalled()
    expect(Events.On).not.toHaveBeenCalled()
  })

  it('opens external URLs through the native runtime', async () => {
    activateDesktop()
    expect(isWailsDesktop()).toBe(true)
    expect(openExternalURL('https://github.com/georgebuilds/degu/releases')).toBe(true)
    await vi.waitFor(() => expect(Browser.OpenURL).toHaveBeenCalledWith('https://github.com/georgebuilds/degu/releases'))
  })

  it.each([false, true])('acknowledges close after flushing, with failure %s', async fails => {
    activateDesktop()
    const off = vi.fn()
    vi.mocked(Events.On).mockReturnValue(off)
    const flush = vi.fn(async () => {
      expect(Events.Emit).not.toHaveBeenCalled()
      if (fails) throw new Error('save failed')
    })
    const unsubscribe = subscribeBeforeCloseFlush(flush)
    await vi.waitFor(() => expect(Events.On).toHaveBeenCalledWith('degu:before-close', expect.any(Function)))
    const [, handler] = vi.mocked(Events.On).mock.calls[0]!
    handler({ name: 'degu:before-close', data: null })
    await vi.waitFor(() => expect(Events.Emit).toHaveBeenCalledWith('degu:flushed'))
    expect(flush).toHaveBeenCalledOnce()
    unsubscribe()
    expect(off).toHaveBeenCalledOnce()
  })
})
