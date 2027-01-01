import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { apiError, json, makeTicket, mockApi, renderApp, user } from '../../test/utils'

const unauthorized = () => apiError(401, 'unauthorized', 'Chưa đăng nhập')

async function submitLogin(actions: ReturnType<typeof renderApp>) {
  await actions.type(await screen.findByLabelText('Email'), user.email)
  await actions.type(screen.getByLabelText('Mật khẩu'), 'mat-khau-test')
  await actions.click(screen.getByRole('button', { name: 'Đăng nhập' }))
}

describe('đăng nhập', () => {
  it('thành công thì vào hộp thư', async () => {
    mockApi({
      'GET /api/auth/me': unauthorized,
      'POST /api/auth/login': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [makeTicket()], nextCursor: null }),
    })

    await submitLogin(renderApp('/'))

    expect(await screen.findByRole('link', { name: /Khách A/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: `Tài khoản ${user.name}` })).toBeTruthy()
  })

  it('thất bại thì hiện thông báo của máy chủ', async () => {
    mockApi({
      'GET /api/auth/me': unauthorized,
      'POST /api/auth/login': () => apiError(401, 'invalid_credentials', 'Sai email hoặc mật khẩu'),
    })

    await submitLogin(renderApp('/login'))

    expect((await screen.findByRole('alert')).textContent).toContain('Sai email hoặc mật khẩu')
    expect(screen.getByRole('button', { name: 'Đăng nhập' })).toBeTruthy()
  })

  it('sai quá nhiều lần thì hiện thông báo 429 và vẫn bấm lại được', async () => {
    mockApi({
      'GET /api/auth/me': unauthorized,
      'POST /api/auth/login': () =>
        apiError(429, 'too_many_attempts', 'Đăng nhập sai quá nhiều lần, hãy thử lại sau 15 phút'),
    })

    await submitLogin(renderApp('/login'))

    expect((await screen.findByRole('alert')).textContent).toContain('thử lại sau 15 phút')
    expect(screen.getByRole('button', { name: 'Đăng nhập' }).hasAttribute('disabled')).toBe(false)
  })

  it('gặp 401 ở API khác thì quay về trang đăng nhập', async () => {
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': unauthorized,
    })

    renderApp('/')

    expect(await screen.findByLabelText('Mật khẩu')).toBeTruthy()
  })

  it('đăng xuất thì quay về trang đăng nhập', async () => {
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
      'POST /api/auth/logout': () => new Response(null, { status: 204 }),
    })
    const actions = renderApp('/')

    await actions.click(await screen.findByRole('button', { name: `Tài khoản ${user.name}` }))
    await actions.click(await screen.findByRole('menuitem', { name: 'Đăng xuất' }))

    expect(await screen.findByLabelText('Mật khẩu')).toBeTruthy()
  })
  it('đăng nhập xong quay lại đúng hộp và từ khoá', async () => {
    mockApi({
      'GET /api/auth/me': unauthorized,
      'POST /api/auth/login': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
    })

    await submitLogin(renderApp('/?box=closed&q=an'))

    await screen.findByRole('heading', { name: 'Đã đóng' })
    expect(screen.getByTestId('location').textContent).toBe('/?box=closed&q=an')
  })
})
