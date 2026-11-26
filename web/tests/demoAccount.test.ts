import { afterEach, expect, it, vi } from 'vitest'
import { demoAccount } from '@/utils/demo'

afterEach(() => vi.unstubAllEnvs())

it('returns null outside demo builds', () => {
  vi.stubEnv('VITE_DEMO', 'false')
  expect(demoAccount()).toBeNull()
})

it('returns null when the flag is absent', () => {
  vi.stubEnv('VITE_DEMO', '')
  expect(demoAccount()).toBeNull()
})

it('returns the demo account in demo builds', () => {
  vi.stubEnv('VITE_DEMO', 'true')
  expect(demoAccount()).toEqual({ username: 'admin', password: 'admin888' })
})
