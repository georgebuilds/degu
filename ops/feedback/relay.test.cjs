'use strict'

const assert = require('node:assert/strict')
const { test } = require('node:test')
const { main } = require('./relay.cjs')

function request(payload, contentType = 'application/json') {
  return {
    RESEND_API_KEY: 're_fixture',
    http: {
      method: 'post',
      headers: { 'content-type': contentType },
      body: JSON.stringify(payload),
    },
  }
}

test('rejects unknown fields, oversized input and other content types without delivering', async () => {
  assert.equal((await main(request({ message: 'Fixture', recipient: 'test@example.invalid' }))).statusCode, 400)
  assert.equal((await main(request({ message: 'x'.repeat(9000) }))).statusCode, 400)
  assert.equal((await main(request({ message: 'Fixture' }, 'text/plain'))).statusCode, 415)
  assert.equal((await main({ http: { method: 'OPTIONS' } })).statusCode, 204)
})

test('uses a fixed destination and one provider slot for requests in the same window', async t => {
  t.mock.method(Date, 'now', () => 36_000_000)
  const sent = []
  t.mock.method(globalThis, 'fetch', async (_url, options) => {
    sent.push(options)
    return sent.length === 1
      ? Response.json({ id: '00000000-1234-4000-8000-000000000001' })
      : new Response('', { status: 409 })
  })
  const first = await main(request({ message: 'Fixture' }))
  const second = await main(request({ message: 'Other fixture' }))
  assert.equal(first.statusCode, 202)
  assert.equal(first.body.reference, '00000000-1234-4000-8000-000000000001')
  assert.equal(second.statusCode, 429)
  assert.equal(second.headers['Retry-After'], '1800')
  assert.equal(sent[0].headers['Idempotency-Key'], sent[1].headers['Idempotency-Key'])
  assert.deepEqual(JSON.parse(sent[0].body).to, ['george@georgebuilds.com'])
  assert.equal(JSON.parse(sent[0].body).text, 'Fixture')
})
