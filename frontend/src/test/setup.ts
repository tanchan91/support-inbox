import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { FakeWebSocket } from './fakeWebSocket'
import { stubMatchMedia } from './matchMedia'

beforeEach(() => {
  // Default: a 1440px wide screen, and the system uses the light theme.
  stubMatchMedia({ width: 1440 })
  window.localStorage.clear()
  // jsdom has a real WebSocket, which would try to connect to the outside.
  FakeWebSocket.instances = []
  vi.stubGlobal('WebSocket', FakeWebSocket)
  // cmdk needs these two APIs, which jsdom does not have.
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
