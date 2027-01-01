import { vi } from 'vitest'

// jsdom không có matchMedia. Trả về hàm để test giả lập hệ thống đổi giao diện.
export function stubMatchMedia({ width, dark = false }: { width: number; dark?: boolean }) {
  let isDark = dark
  const listeners = new Set<() => void>()
  vi.stubGlobal('matchMedia', (query: string) => ({
    get matches() {
      const minWidth = /min-width: (\d+)px/.exec(query)
      if (minWidth) return width >= Number(minWidth[1])
      return query.includes('dark') && isDark
    },
    addEventListener: (_type: string, listener: () => void) => listeners.add(listener),
    removeEventListener: (_type: string, listener: () => void) => listeners.delete(listener),
  }))
  return {
    setDark(value: boolean) {
      isDark = value
      listeners.forEach((listener) => listener())
    },
  }
}
