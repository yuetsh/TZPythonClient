export interface ApiResp<T = any> {
  code: number
  message: string
  data: T
}

export class ApiError extends Error {
  code: number
  status: number
  constructor(message: string, code: number, status: number) {
    super(message)
    this.code = code
    this.status = status
  }
}

let csrfToken = ''
export function setCsrfToken(t: string) {
  csrfToken = t || ''
}

export async function api<T = any>(
  method: string,
  url: string,
  body?: any,
  opts?: { headers?: Record<string, string>; download?: boolean },
): Promise<T> {
  const headers: Record<string, string> = { ...(opts?.headers || {}) }
  let payload: BodyInit | undefined
  if (body !== undefined && body !== null) {
    if (body instanceof FormData) {
      payload = body
    } else {
      headers['Content-Type'] = 'application/json'
      payload = JSON.stringify(body)
    }
  }
  let resp: Response
  try {
    resp = await fetch(url, { method, headers, body: payload, credentials: 'same-origin' })
  } catch (e) {
    throw new ApiError('网络错误，无法连接教师机，请检查网络后重试', -1, 0)
  }
  if (resp.ok && opts?.download) return (await resp.blob()) as T
  let json: any = null
  try {
    json = await resp.json()
  } catch (e) {
    json = null
  }
  if (!resp.ok || !json || json.code !== 0) {
    const msg = (json && json.message) || `请求失败（HTTP ${resp.status}）`
    const code = json && typeof json.code === 'number' ? json.code : resp.status
    throw new ApiError(msg, code, resp.status)
  }
  return json.data as T
}

let adminExpiredHandler: (() => void) | null = null
export function setAdminExpiredHandler(handler: (() => void) | null) {
  adminExpiredHandler = handler
}

async function adminRequest<T>(method: string, url: string, body?: any, download = false): Promise<T> {
  // 仅处理当前管理员会话。首次加载和登录时尚无令牌，旧请求也不能使新会话失效。
  const token = csrfToken
  const headers: Record<string, string> = {}
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }
  try {
    const data = await api<T>(method, url, body, { headers, download })
    if (token !== csrfToken) throw new ApiError('登录状态已变更', -1, 0)
    return data
  } catch (e) {
    if (e instanceof ApiError && e.status === 401 && token && token === csrfToken) {
      setCsrfToken('')
      adminExpiredHandler?.()
    }
    throw e
  }
}

export function adminApi<T = any>(method: string, url: string, body?: any): Promise<T> {
  return adminRequest<T>(method, url, body)
}

export function adminDownload(url: string): Promise<Blob> {
  return adminRequest<Blob>('GET', url, undefined, true)
}

export function fmtDateTime(s?: string | null): string {
  if (!s) return ''
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
