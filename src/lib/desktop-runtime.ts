type WailsRuntime = {
  BrowserOpenURL?: (url: string) => void
  EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void
  EventsEmit?: (eventName: string, ...data: unknown[]) => void
}

function getWailsRuntime(): WailsRuntime | null {
  if (typeof window === 'undefined') return null
  const rt = (window as Window & { runtime?: WailsRuntime }).runtime
  return rt && typeof rt === 'object' ? rt : null
}

/**
 * Reports whether the SPA is currently hosted inside a Wails desktop webview
 * (macOS WKWebView, Linux WebKitGTK, or Windows WebView2).
 */
export function isWailsDesktop(): boolean {
  const rt = getWailsRuntime()
  return typeof rt?.BrowserOpenURL === 'function'
}

/**
 * Open an external URL using Wails' native OS launcher when running inside the
 * desktop app (where `<a target="_blank">` and `window.open` are dropped by
 * WKWebView/WebKitGTK). Returns true if Wails handled the navigation.
 */
export function openExternalURL(url: string): boolean {
  const rt = getWailsRuntime()
  if (typeof rt?.BrowserOpenURL === 'function') {
    rt.BrowserOpenURL(url)
    return true
  }
  return false
}

/**
 * Subscribe to the desktop shell's `degu:before-close` event so pending
 * debounced edits flush before the native window exits. Always emits
 * `degu:flushed` in a finally block so application quit is never stalled.
 */
export function subscribeBeforeCloseFlush(
  onFlush: () => Promise<void>
): () => void {
  const rt = getWailsRuntime()
  if (typeof rt?.EventsOn !== 'function') {
    return () => {}
  }
  const off = rt.EventsOn('degu:before-close', () => {
    void Promise.resolve()
      .then(() => onFlush())
      .catch(() => {})
      .finally(() => {
        rt.EventsEmit?.('degu:flushed')
      })
  })
  return typeof off === 'function' ? off : () => {}
}
