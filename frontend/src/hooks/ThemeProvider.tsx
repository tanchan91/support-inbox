import { useLayoutEffect, useState, type ReactNode } from 'react'
import { readStorage, writeStorage } from '@/lib/storage'
import { ThemeContext, type Theme } from './theme'
import { useMediaQuery } from './useMediaQuery'

const KEY = 'inbox.theme'

function readTheme(): Theme {
  const stored = readStorage(KEY)
  return stored === 'light' || stored === 'dark' ? stored : 'system'
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState(readTheme)
  const systemDark = useMediaQuery('(prefers-color-scheme: dark)')
  const isDark = theme === 'dark' || (theme === 'system' && systemDark)

  useLayoutEffect(() => {
    const root = document.documentElement
    root.classList.add('theme-switching')
    root.classList.toggle('dark', isDark)
    // Wait for the next frame before turning the transition back on, once the new colors are applied.
    const frame = requestAnimationFrame(() => root.classList.remove('theme-switching'))
    return () => cancelAnimationFrame(frame)
  }, [isDark])

  function setTheme(next: Theme) {
    writeStorage(KEY, next)
    setThemeState(next)
  }

  return <ThemeContext value={{ theme, isDark, setTheme }}>{children}</ThemeContext>
}
