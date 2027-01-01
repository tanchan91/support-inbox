import { describe, expect, it, vi } from 'vitest'
import { json, mockApi } from '../test/utils'
import { api } from './client'

describe('API client', () => {
  it('đọc được lỗi theo định dạng của API', async () => {
    mockApi({
      'POST /api/auth/login': () =>
        json(
          { error: { code: 'invalid_request', message: 'Dữ liệu sai', fields: { email: 'bắt buộc' } } },
          400,
        ),
    })

    await expect(api.login('', '')).rejects.toMatchObject({
      status: 400,
      code: 'invalid_request',
      message: 'Dữ liệu sai',
      fields: { email: 'bắt buộc' },
    })
  })

  it('xử lý được lỗi không phải JSON', async () => {
    mockApi({ 'GET /api/auth/me': () => new Response('<h1>Bad Gateway</h1>', { status: 502 }) })

    await expect(api.me()).rejects.toMatchObject({
      status: 502,
      code: 'unknown',
      message: 'Máy chủ trả về lỗi (HTTP 502).',
    })
  })

  it('báo lỗi dễ hiểu khi mất mạng', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))

    await expect(api.me()).rejects.toMatchObject({ status: 0, code: 'network_error' })
  })

  it('chấp nhận 204 không có body', async () => {
    mockApi({ 'POST /api/auth/logout': () => new Response(null, { status: 204 }) })

    await expect(api.logout()).resolves.toBeUndefined()
  })
})
