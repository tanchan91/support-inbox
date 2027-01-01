import { act, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { stubMatchMedia } from '../../test/matchMedia'
import { json, mockApi, renderApp, user } from '../../test/utils'

const emptyInbox = () =>
  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
  })

const isDark = () => document.documentElement.classList.contains('dark')
const accountButton = () => screen.findByRole('button', { name: `Tài khoản ${user.name}` })

describe('thanh bên', () => {
  it('hiện số lượng của từng hộp và đánh dấu hộp đang xem', async () => {
    emptyInbox()
    renderApp('/')

    const open = await screen.findByRole('link', { name: 'Cần trả lời, 3' })
    expect(open.getAttribute('aria-current')).toBe('true')
    expect(screen.getByRole('link', { name: 'Chờ khách, 1' })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Đã đóng, 12' })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Tất cả, 16' })).toBeTruthy()
  })
})

describe('giao diện sáng tối', () => {
  it('nhớ lựa chọn sau khi tải lại', async () => {
    emptyInbox()
    const actions = renderApp('/')
    await actions.click(await accountButton())
    await actions.click(await screen.findByRole('menuitemradio', { name: 'Tối' }))

    await waitFor(() => expect(isDark()).toBe(true))
    expect(window.localStorage.getItem('inbox.theme')).toBe('dark')
  })

  it('đọc lựa chọn đã lưu', async () => {
    window.localStorage.setItem('inbox.theme', 'dark')
    emptyInbox()
    renderApp('/')
    await accountButton()

    expect(isDark()).toBe(true)
  })

  it('theo hệ thống thì đổi ngay khi hệ thống đổi', async () => {
    const system = stubMatchMedia({ width: 1440 })
    emptyInbox()
    renderApp('/')
    await accountButton()
    expect(isDark()).toBe(false)

    act(() => system.setDark(true))
    expect(isDark()).toBe(true)
  })

  it('không hỏng khi trình duyệt chặn localStorage', async () => {
    const blocked = vi.spyOn(window, 'localStorage', 'get').mockImplementation(() => {
      throw new Error('blocked')
    })
    emptyInbox()
    renderApp('/')

    expect(await accountButton()).toBeTruthy()
    expect(blocked).toHaveBeenCalled()
    blocked.mockRestore()
  })
})

describe('phím tắt', () => {
  it('đóng bảng phím tắt mở từ menu thì focus về nút tài khoản', async () => {
    emptyInbox()
    const actions = renderApp('/')
    const account = await accountButton()
    await actions.click(account)
    await actions.click(await screen.findByRole('menuitem', { name: 'Phím tắt' }))
    await screen.findByRole('dialog', { name: 'Phím tắt' })

    await actions.keyboard('{Escape}')

    await waitFor(() => expect(document.activeElement).toBe(account))
  })
})
