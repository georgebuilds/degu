import assert from 'node:assert/strict'
import { once } from 'node:events'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { test } from 'node:test'
import { chromium } from 'playwright'

test('settings keeps keyboard focus and the report form preserves failed drafts', { timeout: 30_000 }, async t => {
  const html = await readFile('dist/index.html')
  const api = new Map([
    ['/api/info', { root: '/fixtures/library', version: 'test' }],
    ['/api/tags', {}],
    ['/api/scan', { root: '/fixtures/library', entries: [] }],
    ['/api/legacy-index/status', { available: false }],
  ])
  const server = createServer((req, res) => {
    if (req.url === '/') {
      res.writeHead(200, { 'content-type': 'text/html' }).end(html)
    } else if (api.has(req.url)) {
      res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(api.get(req.url)))
    } else {
      res.writeHead(404).end()
    }
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const origin = `http://127.0.0.1:${server.address().port}`
  const browser = await chromium.launch()
  t.after(() => browser.close())
  const page = await browser.newPage()
  page.setDefaultTimeout(8_000)

  const submissions = []
  await page.route('**/*', route => {
    const url = route.request().url()
    if (url.startsWith(origin + '/')) return route.continue()
    if (url !== 'https://feedback.test/degu') return route.abort()
    const headers = {
      'access-control-allow-origin': origin,
      'access-control-allow-methods': 'POST',
      'access-control-allow-headers': 'Content-Type',
    }
    if (route.request().method() === 'OPTIONS') return route.fulfill({ status: 204, headers })
    submissions.push(route.request().postDataJSON())
    if (submissions.length === 1) return route.fulfill({ status: 429, headers })
    return route.fulfill({ status: 200, headers, json: { reference: 'test-reference' } })
  })

  await page.goto(origin)
  const opener = page.getByRole('button', { name: 'Settings', exact: true })
  await opener.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  const close = dialog.getByRole('button', { name: 'Close settings' })
  const report = dialog.getByRole('button', { name: 'Report a bug' })
  const focused = async control => {
    assert.ok(await control.evaluate(el => document.activeElement === el), `Expected focus on ${control}`)
  }

  await close.waitFor()
  await focused(close)
  await page.keyboard.press('Shift+Tab')
  await focused(report)
  await page.keyboard.press('Tab')
  await focused(close)
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.press('Enter')
  await dialog.getByText(/Mode: Local server/).waitFor()
  await page.keyboard.press('Tab')
  const description = dialog.getByRole('textbox', { name: 'What happened?' })
  await focused(description)
  await description.fill('Disposable browser test')
  await dialog.getByRole('button', { name: 'Send report' }).press('Enter')
  await dialog.getByText(/draft is still here/).waitFor()
  assert.equal(await description.inputValue(), 'Disposable browser test')
  assert.deepEqual(submissions, [{ message: 'Disposable browser test' }])

  await dialog.getByRole('checkbox', { name: 'Include app and OS details' }).check()
  await dialog.getByRole('button', { name: 'Send report' }).press('Enter')
  await dialog.getByText(/test-reference/).waitFor()
  assert.equal(submissions.length, 2)
  assert.equal(submissions[1].message, 'Disposable browser test')
  assert.match(submissions[1].diagnostics, /^Mode: Local server\nOS: .*\nVersion: test$/)
  assert.doesNotMatch(submissions[1].diagnostics, /\/fixtures\/library/)

  await page.keyboard.press('Escape')
  await dialog.waitFor({ state: 'hidden' })
  await focused(opener)
})
