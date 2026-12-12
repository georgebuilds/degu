'use strict'

const slotLengthMs = 30 * 60 * 1000
const maxBodyBytes = 8 * 1024
const headers = {
  'Cache-Control': 'no-store',
  'Content-Type': 'application/json',
}

function reply(statusCode, body, extraHeaders = {}) {
  return { statusCode, body, headers: { ...headers, ...extraHeaders } }
}

function parseReport(http) {
  if (typeof http.body !== 'string') return null
  const encoding = http.isBase64Encoded ? 'base64' : 'utf8'
  if (Buffer.byteLength(http.body, encoding) > maxBodyBytes) return null
  try {
    const json = Buffer.from(http.body, encoding).toString('utf8')
    const data = JSON.parse(json)
    if (!data || typeof data !== 'object' || Array.isArray(data)) return null
    if (Object.keys(data).some(key => key !== 'message' && key !== 'diagnostics')) return null
    const message = typeof data.message === 'string' ? data.message.trim() : ''
    const diagnostics = data.diagnostics
    if (!message || message.length > 2000) return null
    if (diagnostics !== undefined && (typeof diagnostics !== 'string' || diagnostics.length > 240)) return null
    return { message, diagnostics }
  } catch {
    return null
  }
}

async function main(event) {
  const http = event?.http
  const method = http?.method?.toUpperCase()
  if (method === 'OPTIONS') return reply(204, '')
  if (method !== 'POST') return reply(405, { error: 'method_not_allowed' }, { Allow: 'POST, OPTIONS' })
  if (http.headers?.['content-type']?.split(';', 1)[0].trim().toLowerCase() !== 'application/json') {
    return reply(415, { error: 'expected_json' })
  }
  const report = parseReport(http)
  if (!report) return reply(400, { error: 'invalid_report' })

  const apiKey = process.env.RESEND_API_KEY || event.RESEND_API_KEY
  if (typeof apiKey !== 'string' || !apiKey.startsWith('re_')) return reply(503, { error: 'unavailable' })

  const slot = Math.floor(Date.now() / slotLengthMs)
  // A provider-enforced slot caps delivery across cold starts and concurrent instances.
  // Resend returns the first receipt for an identical retry and 409 for a different report.
  try {
    const response = await fetch('https://api.resend.com/emails', {
      method: 'POST',
      redirect: 'error',
      headers: {
        Authorization: `Bearer ${apiKey}`,
        'Content-Type': 'application/json',
        'Idempotency-Key': `degu-feedback-${slot}`,
      },
      body: JSON.stringify({
        from: 'Degu Feedback <degu-feedback@mail.playpersona.app>',
        to: ['george@georgebuilds.com'],
        subject: '[Degu] Bug report',
        text: report.diagnostics ? `${report.message}\n\n${report.diagnostics}` : report.message,
        tags: [{ name: 'project', value: 'degu' }],
      }),
      signal: AbortSignal.timeout(2500),
    })
    if (response.status === 409 || response.status === 429) {
      const retryAfter = Math.ceil(((slot + 1) * slotLengthMs - Date.now()) / 1000)
      return reply(429, { error: 'busy' }, { 'Retry-After': String(Math.max(1, retryAfter)) })
    }
    const result = response.ok ? await response.json() : null
    if (typeof result?.id !== 'string' || !/^[a-f0-9-]{36}$/i.test(result.id)) {
      return reply(502, { error: 'delivery_unconfirmed' })
    }
    return reply(202, { reference: result.id })
  } catch {
    return reply(502, { error: 'delivery_unconfirmed' })
  }
}

exports.main = main
