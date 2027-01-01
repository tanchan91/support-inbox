import { vi } from 'vitest'

// jsdom has no matchMedia. Returns a function so a test can simulate the system changing its theme.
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
