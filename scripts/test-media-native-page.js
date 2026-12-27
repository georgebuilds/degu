// Inserted into a disposable test build's index.html by the Linux CI job.
const delay = ms => new Promise(resolve => setTimeout(resolve, ms))

async function until(description, get) {
  const deadline = Date.now() + 20_000
  while (Date.now() < deadline) {
    const result = get()
    if (result) return result
    await delay(50)
  }
  throw new Error(`Timed out waiting for ${description}`)
}

async function click(label, root = document) {
  const button = await until(label, () => [...root.querySelectorAll('button')].find(
    element => !element.disabled && (element.textContent.trim() === label || element.getAttribute('aria-label') === label),
  ))
  button.click()
}

async function preview(name) {
  const file = await until(name, () => [...document.querySelectorAll('[role="button"]')].find(
    element => element.getAttribute('aria-label') === name,
  ))
  file.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
  return until('media preview', () => document.querySelector('[aria-labelledby="preview-modal-title"]'))
}

const realFetch = window.fetch.bind(window)
const external = []
let skipWasmOnce = true
window.fetch = (input, init) => {
  const url = new URL(input instanceof Request ? input.url : input, location.href)
  if (url.host !== location.host || url.protocol !== location.protocol) {
    external.push(url.href)
    return Promise.reject(new Error('The native test WebView is offline'))
  }
  if (skipWasmOnce && url.pathname === '/ffmpeg/ffmpeg-core.wasm') {
    skipWasmOnce = false
    return Promise.resolve(new Response(null, { status: 404 }))
  }
  return realFetch(input, init)
}

async function scrub(result) {
  await click('Scrub…')
  const dialog = await until('scrub dialog', () => document.querySelector('[aria-labelledby="scrub-modal-title"]'))
  await click('Run', dialog)
  await until(String(result), () => result.test(dialog.textContent))
}

let result
try {
  await click('Library — browse files')
  const valid = await preview('fixture.webm')
  await until('video decode', () => {
    const video = valid.querySelector('video')
    if (video?.error) throw new Error(`WebView video error ${video.error.code} (${video.error.message})`)
    return video?.readyState >= 2
  })
  await click('Export trim', valid)
  await until('missing local WASM error', () => valid.textContent.includes('HTTP 404 fetching /ffmpeg/ffmpeg-core.wasm'))
  await click('Export trim', valid)
  await until('trim export', () => valid.textContent.includes('Trim saved'))
  await scrub(/Scrubbed:\s*1/)
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
  if (valid.isConnected) await click('Close', valid)
  await preview('corrupt.webm')
  await scrub(/Failed:\s*1/)
  if (external.length > 0) throw new Error(`Unexpected requests: ${external.join(', ')}`)
  result = 'pass'
} catch (error) {
  result = String(error)
}

const tags = await (await realFetch('/api/tags')).json()
tags.tags['media-smoke-result'] = [result]
const response = await realFetch('/api/tags', {
  method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(tags),
})
if (!response.ok) throw new Error(`Could not save smoke result: ${response.status}`)
