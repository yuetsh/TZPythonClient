import { afterEach, expect, test } from 'bun:test'
import { adminApi, adminDownload, api, setCsrfToken, setAdminExpiredHandler } from './api'

const originalFetch = globalThis.fetch
const response = (status: number) => Response.json({ code: status, message: '请求失败' }, { status })

afterEach(() => {
  globalThis.fetch = originalFetch
  setCsrfToken('')
  setAdminExpiredHandler(null)
})

test('only an authenticated admin 401 expires the current session, once', async () => {
  let expired = 0
  setAdminExpiredHandler(() => expired++)
  globalThis.fetch = (async () => response(401)) as typeof fetch
  await expect(adminApi('GET', '/api/admin/me')).rejects.toMatchObject({ status: 401 })
  setCsrfToken('current')
  await expect(api('GET', '/api/student/exam')).rejects.toMatchObject({ status: 401 })
  expect(expired).toBe(0)
  const calls = await Promise.allSettled([adminApi('GET', '/api/admin/info'), adminDownload('/api/admin/export/submissions.csv')])
  expect(calls.map(c => c.status)).toEqual(['rejected', 'rejected'])
  expect(expired).toBe(1)
})

test('late 401, forbidden writes and network failures leave the new session active', async () => {
  let expired = 0
  setAdminExpiredHandler(() => expired++)
  setCsrfToken('old')
  globalThis.fetch = (async () => response(401)) as typeof fetch
  const old = adminApi('GET', '/api/admin/info')
  setCsrfToken('new')
  await expect(old).rejects.toMatchObject({ status: 401 })
  globalThis.fetch = (async () => response(403)) as typeof fetch
  await expect(adminApi('POST', '/api/admin/password')).rejects.toMatchObject({ status: 403 })
  globalThis.fetch = (async () => { throw new Error('offline') }) as typeof fetch
  await expect(adminApi('GET', '/api/admin/info')).rejects.toMatchObject({ status: 0 })
  expect(expired).toBe(0)
})

test('expired CSV downloads use the same handler', async () => {
  let expired = 0
  setAdminExpiredHandler(() => expired++)
  setCsrfToken('current')
  globalThis.fetch = (async () => response(401)) as typeof fetch
  await expect(adminDownload('/api/admin/export/submissions.csv')).rejects.toMatchObject({ status: 401 })
  expect(expired).toBe(1)
})
