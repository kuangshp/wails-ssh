import assert from 'node:assert/strict'
import test from 'node:test'
import { RemoteAccessChanged, RemoteFileAccess, runRemoteArchive } from '../src/features/remote-files/access.ts'

test('archive uses noninteractive sudo first and retries only authorization failures', async () => {
  const passwords: string[] = []
  const path = await runRemoteArchive(async password => {
    passwords.push(password)
    return password === 'fixture-only' ? { allowed: true, path: '/home/20261208xx.tar.gz', message: '' } : { allowed: false, path: '', message: 'password required' }
  }, async () => 'fixture-only', () => true)
  assert.equal(path, '/home/20261208xx.tar.gz')
  assert.deepEqual(passwords, ['', 'fixture-only'])
  let prompts = 0
  await assert.rejects(runRemoteArchive(async () => { throw new Error('archive is invalid') }, async () => { prompts++; return '' }, () => true), /archive is invalid/)
  assert.equal(prompts, 0)
})

test('exiting root and entering root again invalidates a pending archive password', async () => {
  const access = new RemoteFileAccess({ SetRemoteSudo: async () => ({ allowed: true, message: '' }) }, async () => undefined)
  await access.setMode('tab', true)
  let attempts = 0
  await assert.rejects(access.run('tab', isCurrent => runRemoteArchive(async () => {
    attempts++
    return { allowed: false, path: '', message: 'password required' }
  }, async () => {
    await access.setMode('tab', false)
    await access.setMode('tab', true)
    return 'fixture-only'
  }, isCurrent)), RemoteAccessChanged)
  assert.equal(attempts, 1)
})

test('cancellation and identity changes never submit a password to another identity', async () => {
  for (const change of [false, true]) {
    let current = true, attempts = 0
    await assert.rejects(runRemoteArchive(async () => {
      attempts++
      return { allowed: false, path: '', message: 'password required' }
    }, async () => {
      if (change) current = false
      return change ? 'fixture-only' : undefined
    }, () => current), change ? RemoteAccessChanged : /已取消/)
    assert.equal(attempts, 1)
  }
})
