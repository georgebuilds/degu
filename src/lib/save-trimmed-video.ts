export type TrimSaveLocation = 'currentFolder' | 'saveAsPicker' | 'download'

const MAX_AUTO_NUMBER_ATTEMPTS = 999

function numberedFilename(name: string, index: number): string {
  const dot = name.lastIndexOf('.')
  if (dot <= 0) return `${name}-${index}`
  return `${name.slice(0, dot)}-${index}${name.slice(dot)}`
}

async function fileExistsInDir(
  dir: FileSystemDirectoryHandle,
  name: string
): Promise<boolean> {
  try {
    await dir.getFileHandle(name, { create: false })
    return true
  } catch (err) {
    if (err instanceof DOMException && err.name === 'NotFoundError') {
      return false
    }
    throw err
  }
}

async function writeToDirectory(
  dir: FileSystemDirectoryHandle,
  name: string,
  blob: Blob
): Promise<boolean> {
  try {
    const fh = await dir.getFileHandle(name, { create: true })
    const w = await fh.createWritable()
    try {
      await w.write(blob)
    } finally {
      await w.close()
    }
    return true
  } catch (err) {
    if (err instanceof DOMException && err.name === 'NotAllowedError') {
      // Permission revoked between check and write — let caller fall back.
      return false
    }
    throw err
  }
}

function triggerBlobDownload(blob: Blob, filename: string): boolean {
  if (typeof document === 'undefined' || typeof document.createElement !== 'function') {
    return false
  }
  const url = URL.createObjectURL(blob)
  try {
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.style.display = 'none'
    document.body?.appendChild(a)
    a.click()
    a.remove()
    return true
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

/**
 * Write a trimmed video blob:
 * 1. When `directoryHandle` is available and `suggestedName` does not exist, write directly.
 * 2. If `suggestedName` already exists and `showSaveFilePicker` is unavailable (Wails
 *    macOS/Linux webviews, Safari, Firefox), pick the first unused numbered sibling name
 *    (e.g. `clip.trimmed-2.mp4`) and write to `directoryHandle`.
 * 3. Otherwise use `showSaveFilePicker` when supported, or fall back to a browser
 *    `<a download>` blob download.
 */
export type SaveTrimmedVideoOptions = {
  /** Called with the actual filename written when saved to a sibling folder or download. */
  onResolvedName?: (name: string) => void
}

export async function saveTrimmedVideoBlob(
  blob: Blob,
  suggestedName: string,
  directoryHandle: FileSystemDirectoryHandle | null,
  options?: SaveTrimmedVideoOptions
): Promise<TrimSaveLocation> {
  const hasSavePicker =
    typeof window !== 'undefined' && 'showSaveFilePicker' in window

  if (directoryHandle) {
    const exists = await fileExistsInDir(directoryHandle, suggestedName)
    if (!exists) {
      if (await writeToDirectory(directoryHandle, suggestedName, blob)) {
        options?.onResolvedName?.(suggestedName)
        return 'currentFolder'
      }
    } else if (!hasSavePicker) {
      for (let n = 2; n <= MAX_AUTO_NUMBER_ATTEMPTS; n++) {
        const candidate = numberedFilename(suggestedName, n)
        if (!(await fileExistsInDir(directoryHandle, candidate))) {
          if (await writeToDirectory(directoryHandle, candidate, blob)) {
            options?.onResolvedName?.(candidate)
            return 'currentFolder'
          }
          break
        }
      }
    }
  }

  if (!hasSavePicker) {
    if (triggerBlobDownload(blob, suggestedName)) {
      options?.onResolvedName?.(suggestedName)
      return 'download'
    }
    throw new Error('Saving is not supported in this browser.')
  }

  const win = window as unknown as Window & {
    showSaveFilePicker: (
      options?: {
        suggestedName?: string
        types?: Array<{
          description: string
          accept: Record<string, string[]>
        }>
      }
    ) => Promise<FileSystemFileHandle>
  }
  const picked = await win.showSaveFilePicker({
    suggestedName,
    types: [
      {
        description: 'Video',
        accept: {
          'video/*': ['.mp4', '.webm', '.mov', '.mkv', '.m4v', '.avi'],
        },
      },
    ],
  })
  const writable = await picked.createWritable()
  try {
    await writable.write(blob)
  } finally {
    await writable.close()
  }
  return 'saveAsPicker'
}

export function trimmedFilenameSuggestion(originalName: string): string {
  const dot = originalName.lastIndexOf('.')
  if (dot <= 0) return `${originalName}.trimmed.mp4`
  const base = originalName.slice(0, dot)
  const ext = originalName.slice(dot)
  return `${base}.trimmed${ext}`
}
