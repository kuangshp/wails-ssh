import assert from 'node:assert/strict'
import test from 'node:test'
import { confirmHostKey, parseHostKeyError } from '../src/host-trust.ts'

const payload = { host: 'server.example', port: 2222, key: 'ssh-ed25519 fixture', fingerprint: 'SHA256:new', previousFingerprints: ['SHA256:old'] }

test('changed and first-time host keys use separate explicit confirmation actions', async () => {
  const calls: unknown[][] = []
  const backend = {
    TrustHost: async (...args: [string, number, string]) => { calls.push(['trust', ...args]) },
    ReplaceHostKey: async (...args: [string, number, string, string[]]) => { calls.push(['replace', ...args]) },
  }
  const changed = parseHostKeyError('SSH handshake failed: HOST_KEY_CHANGED:' + JSON.stringify(payload))!
  assert.equal(changed.changed, true)
  assert.deepEqual(changed.previousFingerprints, ['SHA256:old'])
  assert.equal(calls.length, 0, 'parsing a change must not update trust')
  await confirmHostKey(backend, changed)
  const first = parseHostKeyError('HOST_KEY_UNKNOWN:' + JSON.stringify(payload))!
  assert.equal(first.changed, false)
  await confirmHostKey(backend, first)
  assert.deepEqual(calls, [['replace', payload.host, 2222, payload.key, ['SHA256:old']], ['trust', payload.host, 2222, payload.key]])
})

test('revocations and malformed prompts cannot offer a trust replacement', () => {
  assert.equal(parseHostKeyError('knownhosts: key is revoked'), null)
  assert.equal(parseHostKeyError('HOST_KEY_CHANGED:{invalid'), null)
  for (const fields of [{ port: 0 }, { port: 65536 }, { key: null }, { previousFingerprints: [] }, { previousFingerprints: [false] }]) {
    assert.equal(parseHostKeyError('HOST_KEY_CHANGED:' + JSON.stringify({ ...payload, ...fields })), null)
  }
})
