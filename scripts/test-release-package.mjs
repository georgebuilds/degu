import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { test } from 'node:test'
import { assetNames, releaseNotes, verifyAssets } from './stage-release.mjs'

const tag = `v${process.env.VERSION}`
const platform = process.env.PLATFORM

test('staging rejects damaged or missing downloads', async t => {
  const scratch = await mkdtemp(join(tmpdir(), 'degu-checksums-'))
  t.after(() => rm(scratch, { recursive: true, force: true }))
  for (const name of assetNames('v0.0.1', ['windows'])) {
    await writeFile(join(scratch, name), name)
    const digest = createHash('sha256').update(name).digest('hex')
    await writeFile(join(scratch, name + '.sha256'), `${digest} *${name}\r\n`)
  }
  await verifyAssets(scratch, 'v0.0.1', ['windows'])
  await writeFile(join(scratch, 'degu-v0.0.1-windows-amd64.zip'), 'changed')
  await assert.rejects(verifyAssets(scratch, 'v0.0.1', ['windows']), /Checksum mismatch/)
  await rm(join(scratch, 'degu-v0.0.1-windows-amd64.zip.sha256'))
  await assert.rejects(verifyAssets(scratch, 'v0.0.1', ['windows']))
  assert.match(releaseNotes('v0.0.1', ['mac']), /macOS 12 or later/)
  assert.doesNotMatch(releaseNotes('v0.0.1', ['mac']), /## Windows/)
})

if (platform) test('native archive and CLI match the shipped layout and serve embedded assets', { timeout: 35_000 }, async t => {
  const release = resolve('release')
  await verifyAssets(release, tag, [platform])
  const [guiArchive, cliName] = assetNames(tag, [platform])
  const scratch = await mkdtemp(join(tmpdir(), 'degu-package-'))
  let cli
  let exited
  t.after(async () => {
    if (cli) cli.kill()
    await exited
    await rm(scratch, { recursive: true, force: true })
  })
  const mediaName = 'media # 100% & café.png'
  await writeFile(join(scratch, mediaName), 'media payload')
  const archive = join(release, guiArchive)
  if (platform === 'mac') {
    execFileSync('ditto', ['-x', '-k', archive, scratch])
    const app = join(scratch, 'degu.app')
    execFileSync('codesign', ['--verify', '--deep', '--strict', app])
    execFileSync('codesign', ['--verify', '--strict', join(release, cliName)])
    const info = JSON.parse(execFileSync('plutil', [
      '-convert', 'json', '-o', '-', join(app, 'Contents/Info.plist'),
    ], { encoding: 'utf8' }))
    assert.equal(info.CFBundleIdentifier, 'com.georgebuilds.degu')
    assert.equal(info.CFBundleExecutable, 'degu')
    assert.equal(info.CFBundleShortVersionString, process.env.VERSION)
    assert.equal(info.LSMinimumSystemVersion, '12.0')
  } else {
    const expected = platform === 'linux' ? 'degu' : 'degu.exe'
    if (platform === 'linux') {
      assert.equal(execFileSync('tar', ['-tf', archive], { encoding: 'utf8' }).trim(), expected)
      execFileSync('tar', ['-xf', archive, '-C', scratch])
      const dynamic = execFileSync('ldd', [join(scratch, expected)], { encoding: 'utf8' })
      assert.match(dynamic, /libgtk-3\.so/)
      assert.match(dynamic, /libwebkit2gtk-4\.1\.so/)
      const arm64 = await readFile(join(release, `degu-cli-${tag}-linux-arm64`))
      assert.equal(arm64.readUInt16LE(18), 183)
    } else {
      execFileSync('7z', ['x', archive, '-o' + scratch, '-y'])
      assert.deepEqual((await readdir(scratch)).sort(), [expected, mediaName].sort())
      const subsystem = async path => {
        const exe = await readFile(path)
        return exe.readUInt16LE(exe.readUInt32LE(0x3c) + 24 + 68)
      }
      assert.equal(await subsystem(join(scratch, expected)), 2)
      assert.equal(await subsystem(join(release, cliName)), 3)
    }
  }

  const cliPath = join(release, cliName)
  assert.equal(execFileSync(cliPath, ['-version'], { encoding: 'utf8' }).trim(), `degu ${process.env.VERSION}`)
  cli = spawn(cliPath, ['-no-browser', '-port', '0', scratch])
  exited = once(cli, 'close')
  const origin = await new Promise((done, reject) => {
    let buffer = ''
    cli.stdout.on('data', chunk => {
      buffer += chunk
      const match = buffer.match(/url\s+(http:\/\/[^\s]+)\n/)
      if (match) done(new URL(match[1]).origin)
    })
    cli.stderr.pipe(process.stderr)
    void exited.then(() => reject(new Error('Packaged CLI exited before reporting its URL')), reject)
  })
  const info = await (await fetch(`${origin}/api/info`)).json()
  assert.equal(info.version, process.env.VERSION)
  assert.ok(info.root.endsWith(scratch.split(/[\\/]/).at(-1)))
  const index = await fetch(origin)
  assert.equal(index.status, 200)
  assert.match(await index.text(), /<title>degu<\/title>/i)
  const wasm = await fetch(`${origin}/ffmpeg/ffmpeg-core.wasm`, { headers: { Range: 'bytes=0-3' } })
  assert.equal(wasm.status, 206)
  assert.equal(wasm.headers.get('content-type'), 'application/wasm')
  assert.deepEqual(Buffer.from(await wasm.arrayBuffer()), Buffer.from([0, 97, 115, 109]))
  const mediaPath = `${origin}/api/file/${encodeURIComponent(mediaName)}`
  assert.equal(await (await fetch(mediaPath)).text(), 'media payload')
  assert.equal((await fetch(mediaPath, { method: 'DELETE' })).status, 403)
})
