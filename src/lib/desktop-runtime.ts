import { Browser, Events, System } from '@wailsio/runtime'

/** True when the frontend is running in the native desktop WebView. */
export function isWailsDesktop(): boolean {
  return typeof window !== 'undefined' && System.IsDesktop()
}

/** Use the native OS launcher for external links in the desktop app. */
export function openExternalURL(url: string): boolean {
  if (!isWailsDesktop()) return false
  void Browser.OpenURL(url).catch(err => console.error('Could not open external URL', err))
  return true
}

/** Acknowledge close after pending tag edits have finished or failed. */
export function subscribeBeforeCloseFlush(onFlush: () => Promise<void>): () => void {
  if (!isWailsDesktop()) return () => {}
  return Events.On('degu:before-close', () => {
    void Promise.resolve()
      .then(onFlush)
      .catch(() => {})
      .then(() => Events.Emit('degu:flushed'))
      .catch(() => {}) // Native close also has a bounded timeout.
  })
}
