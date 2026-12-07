/**
 * Generate an RFC 4122 v4 UUID without requiring a Secure Context.
 *
 * `crypto.randomUUID` is gated by `[SecureContext]` in WebKit/WebKitGTK and is
 * unavailable under custom desktop schemes such as `wails://wails/`. When
 * unavailable, fall back to `crypto.getRandomValues` (available in all contexts).
 */
export function generateUUID(): string {
  const c = globalThis.crypto
  if (typeof c?.randomUUID === 'function') {
    return c.randomUUID()
  }

  const bytes = new Uint8Array(16)
  if (typeof c?.getRandomValues === 'function') {
    c.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i++) {
      bytes[i] = Math.floor(Math.random() * 256)
    }
  }

  // RFC 4122 section 4.4: version 4 + variant 10xx.
  bytes[6] = (bytes[6]! & 0x0f) | 0x40
  bytes[8] = (bytes[8]! & 0x3f) | 0x80

  const hex = Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
