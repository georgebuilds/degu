import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { randomInt } from 'node:crypto'
import { once } from 'node:events'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { test } from 'node:test'
import { setTimeout as delay } from 'node:timers/promises'
import { FFmpeg } from '@ffmpeg/ffmpeg'
import { chromium } from 'playwright'

const fixtureTitle = 'degu media smoke title'
const ffmpeg = new FFmpeg()

async function probe(name, bytes) {
  await ffmpeg.writeFile(name, bytes)
  assert.equal(await ffmpeg.ffprobe([
    '-v', 'error', '-show_format', '-show_streams', '-of', 'json', name, '-o', 'probe.json',
  ]), 0)
  return JSON.parse(await ffmpeg.readFile('probe.json', 'utf8'))
}

test('the embedded app loads, trims and scrubs offline and reports failures', { timeout: 150_000 }, async t => {
  const root = await mkdtemp(join(tmpdir(), 'degu-media-'))
  const children = []
  t.after(async () => {
    for (const [child, exited] of children.reverse()) {
      child.kill()
      const forceStop = setTimeout(() => child.kill('SIGKILL'), 3_000)
      try {
        await exited
      } finally {
        clearTimeout(forceStop)
      }
    }
    ffmpeg.terminate()
    await rm(root, { recursive: true, force: true })
  })
  await ffmpeg.load()
  assert.equal(await ffmpeg.exec([
    '-f', 'lavfi', '-i', 'color=c=red:s=64x64:r=10:d=2',
    '-c:v', 'libvpx', '-g', '10', '-metadata', `title=${fixtureTitle}`, 'fixture.webm',
  ]), 0)
  const original = await ffmpeg.readFile('fixture.webm')
  await writeFile(join(root, 'fixture.webm'), original)
  const corrupt = Buffer.from('Invalid media file\n')
  await writeFile(join(root, 'corrupt.webm'), corrupt)

  const cli = spawn(resolve(process.env.DEGU_TEST_CLI || 'bin/degu'), [
    '-no-browser', '-port', String(randomInt(20_000, 60_000)), root,
  ])
  const exit = once(cli, 'close')
  children.push([cli, exit])
  const origin = await new Promise((resolveOrigin, reject) => {
    let output = ''
    cli.stdout.on('data', chunk => {
      output += chunk
      const match = output.match(/url\s+(http:\/\/[^\s]+)\n/)
      if (match) resolveOrigin(new URL(match[1]).origin)
    })
    cli.stderr.pipe(process.stderr)
    void exit.then(() => reject(new Error(`Degu exited before serving its bundle\n${output}`)), reject)
  })
  const tags = await fetch(`${origin}/api/tags`, {
    method: 'PUT', headers: { Origin: origin, 'Content-Type': 'application/json' },
    body: JSON.stringify({ videoLoops: {
      'fixture.webm': [{ id: 'test-loop', startSec: 0, endSec: 1 }],
    } }),
  })
  assert.equal(tags.status, 200)

  const browser = await chromium.launch()
  t.after(() => browser.close())
  const page = await browser.newPage()
  page.setDefaultTimeout(15_000)
  const external = []
  await page.route('**/*', route => {
    const url = new URL(route.request().url())
    if (url.origin === origin) return route.continue()
    if (route.request().resourceType() !== 'stylesheet' || url.hostname !== 'fonts.googleapis.com') {
      external.push(url.href)
    }
    return route.abort()
  })
  await page.route(`${origin}/`, async route => {
    const response = await route.fetch()
    const headers = response.headers()
    delete headers['cross-origin-opener-policy']
    delete headers['cross-origin-embedder-policy']
    await route.fulfill({ response, headers })
  }, { times: 1 })
  await page.goto(origin)
  assert.equal(await page.evaluate(() => crossOriginIsolated), false)
  await page.getByRole('button', { name: /Library.*browse files/ }).click()
  const preview = name => page.getByRole('button', { name, exact: true }).press('Enter')
  await preview('fixture.webm')
  await page.waitForFunction(() => document.querySelector('video')?.readyState >= 2)

  // A missing embedded asset should surface its local error and allow retry.
  await page.route('**/ffmpeg/ffmpeg-core.wasm', route => route.fulfill({ status: 404 }), { times: 1 })
  const exportTrim = page.getByRole('button', { name: 'Export trim' })
  await exportTrim.click()
  await page.getByText(/HTTP 404 fetching \/ffmpeg\/ffmpeg-core.wasm/).waitFor()
  await exportTrim.click()
  await page.getByText('Trim saved', { exact: true }).waitFor({ timeout: 30_000 })
  assert.deepEqual(await readFile(join(root, 'fixture.webm')), Buffer.from(original))
  const trimmed = await probe('trimmed.webm', await readFile(join(root, 'fixture.trimmed.webm')))
  assert.ok(Number(trimmed.format.duration) > 0 && Number(trimmed.format.duration) <= 1.1)
  assert.equal(trimmed.streams[0].codec_name, 'vp8')

  const scrubDialog = page.getByRole('dialog', { name: 'Scrub metadata' })
  const scrub = async result => {
    await page.getByRole('button', { name: 'Scrub…' }).click()
    await scrubDialog.getByRole('button', { name: 'Run', exact: true }).click()
    await scrubDialog.getByText(result).waitFor({ timeout: 30_000 })
  }
  await scrub(/Scrubbed:\s*1/)
  const scrubbed = await probe('scrubbed.webm', await readFile(join(root, 'fixture.webm')))
  assert.equal(scrubbed.streams[0].codec_name, 'vp8')
  assert.equal(scrubbed.format.tags?.title, undefined)
  assert.equal(Number(scrubbed.format.duration), 2)

  await page.keyboard.press('Escape')
  const validPreview = page.getByRole('dialog', { name: 'fixture.webm' })
  if (await validPreview.isVisible()) await validPreview.getByRole('button', { name: 'Close', exact: true }).click()
  await preview('corrupt.webm')
  await scrub(/Failed:\s*1/)
  assert.deepEqual(await readFile(join(root, 'corrupt.webm')), corrupt)
  assert.deepEqual(external, [])

  if (process.env.DEGU_TEST_DESKTOP) {
    console.log('Chromium media checks passed. Starting the Linux WebView.')
    await page.close()
    await writeFile(join(root, 'fixture.webm'), original)
    await rm(join(root, 'fixture.trimmed.webm'))
    const desktop = spawn(resolve(process.env.DEGU_TEST_DESKTOP), [root], { stdio: 'inherit' })
    children.push([desktop, once(desktop, 'close')])
    let result
    const deadline = Date.now() + 60_000
    while (Date.now() < deadline) {
      const status = await fetch(`${origin}/api/tags`, { signal: AbortSignal.timeout(5_000) })
      assert.equal(status.status, 200)
      const payload = await status.json()
      result = payload.tags['media-smoke-result']?.[0]
      if (result || desktop.exitCode !== null) break
      await delay(100)
    }
    assert.equal(result, 'pass', `Native WebView media test: ${result ?? 'no result'}`)
    const nativeTrim = await probe('native-trim.webm', await readFile(join(root, 'fixture.trimmed.webm')))
    assert.ok(Number(nativeTrim.format.duration) > 0 && Number(nativeTrim.format.duration) <= 1.1)
    const nativeScrub = await probe('native-scrub.webm', await readFile(join(root, 'fixture.webm')))
    assert.equal(nativeScrub.format.tags?.title, undefined)
    assert.equal(Number(nativeScrub.format.duration), 2)
    assert.deepEqual(await readFile(join(root, 'corrupt.webm')), corrupt)
  }
})
