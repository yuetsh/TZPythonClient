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
  opts?: { headers?: Record<string, string> },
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

export function adminApi<T = any>(method: string, url: string, body?: any): Promise<T> {
  const headers: Record<string, string> = {}
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }
  return api<T>(method, url, body, { headers })
}

export function fmtDateTime(s?: string | null): string {
  if (!s) return ''
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
