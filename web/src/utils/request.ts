import axios, { type AxiosRequestConfig } from 'axios'
import { ElMessage } from 'element-plus'
import { getToken } from './token'
import { assertSession, sessionSignal, sessionVersion } from './session'

declare module 'axios' {
  interface InternalAxiosRequestConfig {
    sessionVersion?: number
    sessionToken?: string
  }
}

const SUCCESS_CODE = 200

interface ErrorBody {
  code: number
  msg: string
}

function isErrorBody(body: unknown): body is ErrorBody {
  return (
    typeof body === 'object' &&
    body !== null &&
    'code' in body &&
    (body as ErrorBody).code !== SUCCESS_CODE
  )
}

let unauthorizedHandler: ((msg: string) => void) | undefined

/** 注册登录失效（HTTP 401）时的处理，如跳转登录页 */
export function setUnauthorizedHandler(handler: (msg: string) => void) {
  unauthorizedHandler = handler
}

/** 流式请求等未走 axios 的调用在收到 401 时走同一处理 */
export function notifyUnauthorized(msg: string) {
  unauthorizedHandler?.(msg)
}

const instance = axios.create({
  baseURL: import.meta.env.VITE_API_BASE,
  timeout: 15000,
})

instance.interceptors.request.use((config) => {
  const token = getToken()
  config.sessionVersion = sessionVersion()
  config.sessionToken = token
  config.signal ??= sessionSignal()
  if (token) config.headers.Authorization = `Bearer ${token}`
  return config
})

instance.interceptors.response.use(
  (response) => {
    assertSession(response.config.sessionVersion ?? sessionVersion())
    // 后端失败时 HTTP 状态仍为 200，需通过 body.code 判断
    if (isErrorBody(response.data)) {
      ElMessage.error(response.data.msg || '请求失败')
      return Promise.reject(new Error(response.data.msg))
    }
    return response
  },
  (error) => {
    if (axios.isCancel(error)) return Promise.reject(error)
    assertSession(error.config?.sessionVersion ?? sessionVersion())
    const msg = error.response?.data?.msg || error.response?.data?.message
    if (error.response?.status === 401) {
      if (error.config?.sessionToken === getToken()) {
        unauthorizedHandler?.(msg || '登录已失效，请重新登录')
      }
    } else {
      ElMessage.error(msg || error.message || '网络异常')
    }
    return Promise.reject(error)
  },
)

export function request<T>(config: AxiosRequestConfig): Promise<T> {
  return instance.request<T>(config).then((res) => res.data)
}

export interface DownloadResult {
  blob: Blob
  /** 取自 Content-Disposition，没有时为空字符串 */
  filename: string
}

/** 下载文件；后端业务失败时返回的是 JSON（HTTP 状态仍为 200），此时提示错误并拒绝 */
export async function download(config: AxiosRequestConfig): Promise<DownloadResult> {
  const res = await instance.request<Blob>({ ...config, responseType: 'blob' })
  const blob = res.data
  if (blob.type.includes('json')) {
    let msg = '下载失败'
    try {
      msg = (JSON.parse(await blob.text()) as Partial<ErrorBody>).msg || msg
    } catch {
      // 保留默认提示
    }
    ElMessage.error(msg)
    throw new Error(msg)
  }
  return { blob, filename: parseFilename(String(res.headers['content-disposition'] ?? '')) }
}

function parseFilename(disposition: string): string {
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(disposition)?.[1]
  if (encoded) {
    try {
      return decodeURIComponent(encoded.trim())
    } catch {
      // 回退到 filename 参数
    }
  }
  return /filename="?([^";]+)"?/i.exec(disposition)?.[1]?.trim() ?? ''
}

/** 以浏览器下载的方式保存文件 */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}
