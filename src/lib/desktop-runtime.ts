type WailsWindow = Window & {
  _wails?: { environment?: { OS?: string } }
}

/** Wails injects its environment before the desktop page starts. */
export function isWailsDesktop(): boolean {
  if (typeof window === 'undefined') return false
  const os = (window as WailsWindow)._wails?.environment?.OS
  return os === 'darwin' || os === 'linux' || os === 'windows'
}

/** Use the native OS launcher for external links in the desktop app. */
export function openExternalURL(url: string): boolean {
  if (!isWailsDesktop()) return false
  void import('@wailsio/runtime')
    .then(({ Browser }) => Browser.OpenURL(url))
    .catch(err => console.error('Could not open external URL', err))
  return true
}

/** Acknowledge close after pending tag edits have finished or failed. */
export function subscribeBeforeCloseFlush(onFlush: () => Promise<void>): () => void {
  if (!isWailsDesktop()) return () => {}
  let disposed = false
  let unsubscribe: (() => void) | undefined
  void import('@wailsio/runtime').then(({ Events }) => {
    if (disposed) return
    unsubscribe = Events.On('degu:before-close', () => {
      void Promise.resolve()
        .then(onFlush)
        .catch(() => {})
        .then(() => Events.Emit('degu:flushed'))
        .catch(() => {}) // Native close also has a bounded timeout.
    })
  }).catch(() => {})
  return () => {
    disposed = true
    unsubscribe?.()
  }
}
