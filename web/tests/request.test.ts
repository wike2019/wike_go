import { AxiosError, CanceledError, type InternalAxiosRequestConfig } from 'axios'
import { flushPromises } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import { request, setUnauthorizedHandler } from '@/utils/request'
import { invalidateSession } from '@/utils/session'
import { setToken } from '@/utils/token'
import { ElMessage } from 'element-plus'

vi.mock('element-plus', () => ({ ElMessage: { error: vi.fn() } }))
const unauthorized = vi.fn()
beforeEach(() => {
  vi.clearAllMocks()
  invalidateSession()
  setToken('current-token')
  setUnauthorizedHandler(unauthorized)
})

function unauthorizedError(config: InternalAxiosRequestConfig) {
  return new AxiosError('unauthorized', 'ERR_BAD_REQUEST', config, undefined,
    { status: 401, statusText: 'Unauthorized', config, headers: {}, data: { msg: 'expired' } })
}

it('handles a 401 for the current session', async () => {
  await expect(request({url:'/test',adapter: async config => {throw unauthorizedError(config)}})).rejects.toThrow()
  expect(unauthorized).toHaveBeenCalledExactlyOnceWith('expired')
})

it('does not let a late 401 log out a new session, even with a custom abort signal', async () => {
  let reject!: () => void
  const pending = request({ url:'/test',signal:new AbortController().signal,
    adapter: config => new Promise((_resolve, rejectRequest) => {reject=()=>rejectRequest(unauthorizedError(config))}),
  })
  const assertion = expect(pending).rejects.toBeInstanceOf(CanceledError)
  await flushPromises()
  invalidateSession()
  setToken('new-token')
  reject()
  await assertion
  expect(unauthorized).not.toHaveBeenCalled()
  expect(ElMessage.error).not.toHaveBeenCalled()
})

it('rejects successful responses belonging to an old session', async () => {
  let finish!: () => void
  const pending = request({url:'/test',signal:new AbortController().signal,
    adapter: config => new Promise(resolve => {finish=()=>resolve({config,status:200,statusText:'OK',headers:{},data:{private:true}})}),
  })
  const assertion = expect(pending).rejects.toBeInstanceOf(CanceledError)
  await flushPromises()
  invalidateSession()
  finish()
  await assertion
})
