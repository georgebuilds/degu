/**
 * Read size and lastModified from a FileSystemFileHandle without paying for a
 * full `getFile()` fetch when the handle already exposes them as own numeric
 * properties (as `HttpFileHandle` does from `/api/scan`).
 */
export async function readFileHandleMetadata(
  fh: FileSystemFileHandle
): Promise<{ size: number; lastModified: number }> {
  const cached = fh as unknown as { size?: unknown; lastModified?: unknown }
  if (
    typeof cached.size === 'number' &&
    typeof cached.lastModified === 'number'
  ) {
    return { size: cached.size, lastModified: cached.lastModified }
  }
  const file = await fh.getFile()
  return { size: file.size, lastModified: file.lastModified }
}

/**
 * Read byte size from a FileSystemFileHandle, using a cached numeric `size`
 * property when available to avoid downloading full media bytes in HTTP mode.
 */
export async function readFileHandleSize(
  fh: FileSystemFileHandle
): Promise<number> {
  const cached = fh as unknown as { size?: unknown }
  if (typeof cached.size === 'number') {
    return cached.size
  }
  const file = await fh.getFile()
  return file.size
}
