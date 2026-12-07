import { useEffect, useRef, useState } from 'preact/hooks'
import { getMediaBaseURL } from './api-client'

export type BlobURLState = {
  /** URL to use as src; null while loading or on error. */
  url: string | null
  /** Non-null when getFile() rejected. Stable string for UI fallbacks. */
  error: string | null
}

type DirectURLHandle = FileSystemFileHandle & {
  url?: () => string
  lastModified?: number
  size?: number
}

function resolveDirectMediaURL(handle: FileSystemFileHandle): string | null {
  const maybe = handle as DirectURLHandle
  if (typeof maybe.url !== 'function') return null
  const raw = maybe.url()
  if (!raw) return null
  const mediaBase = getMediaBaseURL()
  const base = raw.startsWith('/') && mediaBase ? `${mediaBase}${raw}` : raw
  const mtime = typeof maybe.lastModified === 'number' ? maybe.lastModified : 0
  const size = typeof maybe.size === 'number' ? maybe.size : 0
  if (mtime > 0 || size > 0) {
    const sep = base.includes('?') ? '&' : '?'
    return `${base}${sep}v=${mtime}-${size}`
  }
  return base
}

/**
 * Loads a playable URL for `handle`.
 *
 * When `handle` exposes a direct HTTP media URL (`HttpFileHandle`), returns
 * that URL immediately so `<img>` and `<video>` stream directly with HTTP
 * Range support instead of buffering entire files into renderer Blobs.
 *
 * Otherwise (FSA `FileSystemFileHandle`), loads a Blob URL via `getFile()` and
 * revokes it on unmount or handle change.
 */
export function useFileBlobURL(handle: FileSystemFileHandle): BlobURLState {
  const directUrl = resolveDirectMediaURL(handle)
  const [state, setState] = useState<BlobURLState>(() =>
    directUrl ? { url: directUrl, error: null } : { url: null, error: null }
  )
  const urlRef = useRef<string | null>(null)
  useEffect(() => {
    if (directUrl) {
      if (urlRef.current) {
        URL.revokeObjectURL(urlRef.current)
        urlRef.current = null
      }
      setState({ url: directUrl, error: null })
      return
    }
    let cancelled = false
    setState({ url: null, error: null })
    void (async () => {
      try {
        const file = await handle.getFile()
        if (cancelled) return
        const u = URL.createObjectURL(file)
        urlRef.current = u
        setState({ url: u, error: null })
      } catch (e) {
        if (cancelled) return
        const msg = e instanceof Error ? e.message : 'Could not read file'
        setState({ url: null, error: msg })
      }
    })()
    return () => {
      cancelled = true
      const u = urlRef.current
      if (u) {
        URL.revokeObjectURL(u)
        urlRef.current = null
      }
    }
  }, [handle, directUrl])
  return directUrl ? { url: directUrl, error: null } : state
}
