import { useEffect } from 'react'

// Keys are event.key in lowercase ("j", "/", "?"), or "mod+k" for Ctrl/⌘+K.
type Shortcuts = Record<string, () => void>

const TYPING = 'input, textarea, select, [contenteditable="true"]'
const OVERLAY = '[role="dialog"], [role="alertdialog"], [role="menu"]'

export function useShortcuts(shortcuts: Shortcuts) {
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      // isComposing: the user is mid-composition with a Vietnamese input method.
      if (event.defaultPrevented || event.isComposing || event.altKey) return
      if (document.querySelector(OVERLAY)) return

      let key = event.key.toLowerCase()
      if (event.ctrlKey || event.metaKey) {
        key = `mod+${key}`
      } else if (event.target instanceof Element && event.target.closest(TYPING)) {
        return
      }

      const action = shortcuts[key]
      if (!action) return
      event.preventDefault()
      action()
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [shortcuts])
}
