import assert from 'node:assert/strict'
import test from 'node:test'
import { RemoteAccessChanged, RemoteFileAccess } from '../src/features/remote-files/access.ts'

const allowed = { allowed: true, message: '' }
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

test('root file authorization is shared by listings and creation, and exit restores the login mode', async () => {
  const calls: { id: string; enabled: boolean; hasPassword: boolean }[] = []
  let prompts = 0
  const access = new RemoteFileAccess({ SetRemoteSudo: async (id, enabled, password) => {
    calls.push({ id, enabled, hasPassword: !!password })
    return enabled && !password ? { allowed: false, message: 'password required' } : allowed
  } }, async () => { prompts++; return 'fixture-only' })
  let created = 0
  const ready = access.setMode('first', true)
  const listing = access.run('first', async () => ['root-owned'])
  const creation = access.run('first', async () => { created++; return 'new folder' })
  assert.equal(created, 0)
  await ready
  assert.deepEqual(await listing, ['root-owned'])
  assert.equal(await creation, 'new folder')
  assert.equal(prompts, 1)
  assert.deepEqual(calls, [{ id: 'first', enabled: true, hasPassword: false }, { id: 'first', enabled: true, hasPassword: true }])
  await access.setMode('first', false)
  assert.equal(calls.at(-1)?.enabled, false)
  await access.run('second', async () => 'ordinary')
  assert.equal(calls.filter(c => c.id === 'second').length, 0)
})

test('late authentication after exit or disconnect never runs an old file mutation', async () => {
  for (const exit of ['exit root', 'disconnect']) {
    const answer = deferred<string | undefined>()
    const prompted = deferred<void>()
    const calls: boolean[] = []
    const access = new RemoteFileAccess({ SetRemoteSudo: async (_id, enabled) => {
      calls.push(enabled)
      return enabled ? { allowed: false, message: 'password required' } : allowed
    } }, () => { prompted.resolve(); return answer.promise })
    const started = access.setMode('tab', true)
    let mutations = 0
    const operation = access.run('tab', async () => { mutations++ })
    const stopped = assert.rejects(started, RemoteAccessChanged)
    const blocked = assert.rejects(operation, RemoteAccessChanged)
    await prompted.promise
    if (exit === 'exit root') await access.setMode('tab', false)
    else access.forget('tab')
    answer.resolve('fixture-only')
    await Promise.all([stopped, blocked])
    assert.equal(mutations, 0)
    assert.equal(calls.filter(Boolean).length, 1, 'stale password was sent after the mode changed')
  }
})

test('cancelled or failed authentication blocks mutation, while an explicit retry can recover', async () => {
  let cancelled = true, prompts = 0, mutations = 0
  const access = new RemoteFileAccess({ SetRemoteSudo: async (_id, _enabled, password) => password ? allowed : { allowed: false, message: 'password required' } }, async () => { prompts++; return cancelled ? undefined : 'fixture-only' })
  await assert.rejects(access.setMode('tab', true), /已取消/)
  await assert.rejects(access.run('tab', async () => { mutations++ }), /已取消/)
  assert.equal(mutations, 0)
  cancelled = false
  await access.run('tab', async () => { mutations++ })
  assert.equal(mutations, 1)
  assert.equal(prompts, 3)
})
