/** @vitest-environment happy-dom */

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, expect, it, vi } from 'vitest'

vi.mock('../lib/api-client', () => ({
  getInfo: async () => ({ version: '0.3.7', root: '/private/media' }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

it('opens a draft with selected diagnostics and excludes the media root', async () => {
  const { BugReportForm } = await import('./BugReportForm')
  render(<BugReportForm />)
  fireEvent.click(screen.getByRole('button', { name: 'Report a bug' }))
  fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Video preview is blank' } })
  const toggle = await screen.findByRole('checkbox', { name: 'Include app and OS details' })
  const draft = screen.getByRole('link', { name: 'Open email draft' })
  expect(draft.getAttribute('href')).not.toContain('0.3.7')
  fireEvent.click(toggle)
  expect(decodeURIComponent(draft.getAttribute('href')!)).toContain('Version: 0.3.7')
  expect(decodeURIComponent(draft.getAttribute('href')!)).not.toContain('/private/media')
})

it('preserves the draft until the relay confirms receipt', async () => {
  vi.resetModules()
  vi.stubEnv('VITE_DEGU_FEEDBACK_URL', 'https://feedback.example.test/')
  const fetch = vi.fn()
    .mockResolvedValueOnce(new Response('', { status: 429 }))
    .mockResolvedValueOnce(Response.json({ reference: 'fixture-42' }))
  vi.stubGlobal('fetch', fetch)
  const { BugReportForm } = await import('./BugReportForm')
  render(<BugReportForm />)
  fireEvent.click(screen.getByRole('button', { name: 'Report a bug' }))
  const message = screen.getByRole('textbox') as HTMLTextAreaElement
  fireEvent.input(message, { target: { value: 'Video preview is blank' } })
  fireEvent.click(screen.getByRole('button', { name: 'Send report' }))
  expect((await screen.findByRole('alert')).textContent).toContain('Support is busy')
  expect(message.value).toBe('Video preview is blank')

  fireEvent.click(screen.getByRole('button', { name: 'Send report' }))
  await waitFor(() => expect(screen.getByRole('status').textContent).toContain('fixture-42'))
  fireEvent.click(screen.getByRole('button', { name: 'Report another bug' }))
  expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('')
  expect(fetch.mock.calls.map(([, options]) => JSON.parse(options.body))).toEqual([
    { message: 'Video preview is blank' },
    { message: 'Video preview is blank' },
  ])
})
