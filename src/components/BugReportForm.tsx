import { useState } from 'preact/hooks'
import { getInfo } from '../lib/api-client'
import { isWailsDesktop, openExternalURL } from '../lib/desktop-runtime'

const configuredEndpoint = import.meta.env.VITE_DEGU_FEEDBACK_URL?.trim()
const reportEndpoint = configuredEndpoint?.startsWith('https://') ? configuredEndpoint : undefined
const maxLength = 2000

async function readDiagnostics(): Promise<string> {
  const info = await getInfo(AbortSignal.timeout(1500)).catch(() => null)
  const mode = isWailsDesktop() ? 'Desktop' : info ? 'Local server' : 'Browser'
  const platform = navigator.userAgent
  const os = /Windows/i.test(platform) ? 'Windows'
    : /Macintosh|Mac OS/i.test(platform) ? 'macOS'
    : /Linux/i.test(platform) ? 'Linux'
    : 'Other'
  return [
    `Mode: ${mode}`,
    `OS: ${os}`,
    info?.version ? `Version: ${info.version}` : '',
  ].filter(Boolean).join('\n')
}

export function BugReportForm() {
  const [open, setOpen] = useState(false)
  const [message, setMessage] = useState('')
  const [diagnostics, setDiagnostics] = useState('')
  const [includeDiagnostics, setIncludeDiagnostics] = useState(false)
  const [sending, setSending] = useState(false)
  const [receipt, setReceipt] = useState('')
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const description = message.trim()
  const report = includeDiagnostics ? `${description}\n\n${diagnostics}` : description
  const mailto = `mailto:george@georgebuilds.com?subject=Degu%20bug%20report&body=${encodeURIComponent(report)}`

  async function sendReport() {
    if (!reportEndpoint || !description || sending) return
    setSending(true)
    setError('')
    try {
      const response = await fetch(reportEndpoint, {
        method: 'POST',
        credentials: 'omit',
        redirect: 'error',
        referrerPolicy: 'no-referrer',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: description, diagnostics: includeDiagnostics ? diagnostics : undefined }),
        signal: AbortSignal.timeout(8000),
      })
      if (response.status === 429) {
        setError('Support is busy. Your draft is still here and can be sent by email.')
        return
      }
      const data = response.ok ? await response.json() : null
      if (typeof data?.reference !== 'string' || !/^[a-zA-Z0-9-]{1,64}$/.test(data.reference)) {
        setError('Could not confirm receipt. Your draft is still here.')
        return
      }
      setReceipt(data.reference)
      setMessage('')
      setIncludeDiagnostics(false)
    } catch {
      setError('Could not reach support. Your draft is still here.')
    } finally {
      setSending(false)
    }
  }

  return (
    <section class="mt-6 border-t border-zinc-800 pt-4 text-sm" aria-label="Support">
      <button
        type="button"
        class="font-medium text-sky-300 underline"
        aria-expanded={open}
        aria-controls="degu-bug-report"
        onClick={() => {
          setOpen(!open)
          if (!open && !diagnostics) void readDiagnostics().then(setDiagnostics)
        }}
      >
        Report a bug
      </button>
      <div id="degu-bug-report" hidden={!open} class="mt-3 space-y-3">
        {receipt ? (
          <div>
            <p role="status">Report received. Reference {receipt}.</p>
            <button type="button" class="mt-2 text-sky-300 underline" onClick={() => setReceipt('')}>
              Report another bug
            </button>
          </div>
        ) : (
          <form
            class="space-y-3"
            onSubmit={event => {
              event.preventDefault()
              void sendReport()
            }}
          >
            <label class="block text-zinc-200">
              What happened?
              <textarea
                class="mt-1 block w-full rounded-lg border border-zinc-700 bg-zinc-900 p-2"
                rows={4}
                required
                maxLength={maxLength}
                value={message}
                disabled={sending}
                onInput={event => {
                  setMessage(event.currentTarget.value)
                  setCopied(false)
                }}
              />
            </label>
            {diagnostics && (
              <div>
                <label class="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={includeDiagnostics}
                    disabled={sending}
                    onChange={event => {
                      setIncludeDiagnostics(event.currentTarget.checked)
                      setCopied(false)
                    }}
                  />
                  Include app and OS details
                </label>
                <pre class="mt-1 whitespace-pre-wrap text-xs text-zinc-400">{diagnostics}</pre>
              </div>
            )}
            <p class="text-xs text-zinc-400">Only your description and any selected details are included.</p>
            {error && <p role="alert" class="text-rose-300">{error}</p>}
            <div class="flex flex-wrap items-center gap-3">
              {reportEndpoint && (
                <button type="submit" class="rounded-lg bg-sky-700 px-3 py-2 text-white disabled:opacity-50" disabled={!description || sending}>
                  {sending ? 'Sending…' : 'Send report'}
                </button>
              )}
              {description && !sending && (
                <a class="text-sky-300 underline" href={mailto} onClick={event => {
                  if (openExternalURL(mailto)) event.preventDefault()
                }}>Open email draft</a>
              )}
              {description && !sending && (
                <button type="button" class="text-sky-300 underline" onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(report)
                    setCopied(true)
                  } catch {
                    setError('Clipboard unavailable. Select and copy your report text.')
                  }
                }}>
                  {copied ? 'Copied' : 'Copy report'}
                </button>
              )}
            </div>
          </form>
        )}
      </div>
    </section>
  )
}
