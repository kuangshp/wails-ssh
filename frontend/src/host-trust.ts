import type { api, HostKey } from './api'

export function parseHostKeyError(message: string): HostKey | null {
  for (const [marker, changed] of [['HOST_KEY_CHANGED:', true], ['HOST_KEY_UNKNOWN:', false]] as const) {
    const index = message.indexOf(marker)
    if (index < 0) continue
    try {
      const key = JSON.parse(message.slice(index + marker.length))
      if (typeof key.host !== 'string' || !Number.isInteger(key.port) || key.port < 1 || key.port > 65535 || typeof key.key !== 'string' || typeof key.fingerprint !== 'string') return null
      if (changed && (!Array.isArray(key.previousFingerprints) || !key.previousFingerprints.length || !key.previousFingerprints.every((value: unknown) => typeof value === 'string'))) return null
      return { ...key, changed }
    } catch { return null }
  }
  return null
}

export function confirmHostKey(backend: Pick<typeof api, 'TrustHost' | 'ReplaceHostKey'>, key: HostKey): Promise<void> {
  return key.changed
    ? backend.ReplaceHostKey(key.host, key.port, key.key, key.previousFingerprints || [])
    : backend.TrustHost(key.host, key.port, key.key)
}
