import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { stubMatchMedia } from './matchMedia'

beforeEach(() => {
  // Mặc định: màn hình rộng 1440px, hệ thống dùng giao diện sáng.
  stubMatchMedia({ width: 1440 })
  window.localStorage.clear()
  // cmdk cần hai API này, jsdom chưa có.
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Element.prototype.scrollIntoView = () => {}
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  document.documentElement.classList.remove('dark')
})
