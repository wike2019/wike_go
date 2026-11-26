import { CanceledError } from 'axios'

let version = 0
let controller = new AbortController()

export function sessionVersion() { return version }
export function sessionSignal() { return controller.signal }

export function invalidateSession() {
  version++
  controller.abort()
  controller = new AbortController()
}

export function assertSession(expected: number) {
  if (expected !== version) throw new CanceledError('会话已切换')
}
