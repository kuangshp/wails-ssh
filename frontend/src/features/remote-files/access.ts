import type { api } from '../../api'

type Backend = Pick<typeof api, 'SetRemoteSudo'>
type Access = { sudo: boolean; ready: Promise<void>; failed: boolean }
export class RemoteAccessChanged extends Error {
  constructor() { super('终端身份或连接已变化，请重试文件操作') }
}

// Credentials live only inside authentication; the backend owns the resulting
// connection until exit, disconnect or an explicit retry.
export class RemoteFileAccess {
  private states = new Map<string, Access>()
  private backend: Backend
  private password: (id: string, message: string) => Promise<string | undefined>
  constructor(backend: Backend, password: (id: string, message: string) => Promise<string | undefined>) { this.backend = backend; this.password = password }

  setMode(id: string, sudo: boolean, retry = false): Promise<void> {
    const previous = this.states.get(id)
    if (previous?.sudo === sudo && !retry) return previous.ready
    const state: Access = { sudo, ready: Promise.resolve(), failed: false }
    this.states.set(id, state)
    state.ready = this.authorize(id, state).catch(error => { state.failed = true; throw error })
    return state.ready
  }

  private async authorize(id: string, state: Access) {
    let password = ''
    const current = () => this.states.get(id) === state
    try {
      let result = await this.backend.SetRemoteSudo(id, state.sudo, password)
      while (!result.allowed && current()) {
        const answer = await this.password(id, result.message)
        if (!current()) throw new RemoteAccessChanged()
        if (answer === undefined) throw new Error('已取消 root 文件操作认证；可点击刷新重试')
        password = answer
        result = await this.backend.SetRemoteSudo(id, state.sudo, password)
      }
      if (!current()) throw new RemoteAccessChanged()
    } finally { password = '' }
  }

  async run<T>(id: string, operation: (isCurrent: () => boolean) => Promise<T>): Promise<T> {
    let state = this.states.get(id)
    if (state?.failed) {
      this.setMode(id, state.sudo, true)
      state = this.states.get(id)
    }
    try {
      await state?.ready
      if (this.states.get(id) !== state) throw new RemoteAccessChanged()
      return await operation(() => this.states.get(id) === state)
    } catch (error) {
      if (state) state.failed = true
      throw error
    }
  }

  forget(id: string) { this.states.delete(id) }
}

type ArchiveResult = Awaited<ReturnType<typeof api.CompressRemote>>

export async function runRemoteArchive(
  operation: (password: string) => Promise<ArchiveResult>,
  requestPassword: (message: string) => Promise<string | undefined>,
  isCurrent: () => boolean,
): Promise<string> {
  let password = ''
  try {
    while (true) {
      if (!isCurrent()) throw new RemoteAccessChanged()
      const result = await operation(password)
      password = ''
      if (!isCurrent()) throw new RemoteAccessChanged()
      if (result.allowed) return result.path
      const answer = await requestPassword(result.message)
      if (!isCurrent()) throw new RemoteAccessChanged()
      if (answer === undefined) throw new Error('已取消远程压缩或解压认证')
      password = answer
    }
  } finally { password = '' }
}
