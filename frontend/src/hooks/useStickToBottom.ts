import { useEffect, useLayoutEffect, useRef, useState } from 'react'

// Being within this distance of the bottom still counts as reading the latest message.
const NEAR_BOTTOM_PX = 48

type Options = {
  // A change here while the user is reading older messages shows the "new message" button.
  latestId: string | undefined
  // The user's own message: always scroll to it.
  latestIsOwn?: boolean
  // Changes when the content height may change without a new message (for example a delivery status).
  layoutKey: string
}

// Scroll rules for a message list: follow the bottom, but never pull away a user who is reading older messages.
export function useStickToBottom({ latestId = '', latestIsOwn = false, layoutKey }: Options) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const atBottomRef = useRef(true)
  // Latest id at the moment the user scrolled up; null while at the bottom.
  const [leftAt, setLeftAt] = useState<string | null>(null)
  const hasNew = leftAt !== null && latestId !== leftAt

  function scrollToBottom() {
    const element = scrollRef.current
    if (element) element.scrollTop = element.scrollHeight
  }

  useLayoutEffect(() => {
    if (atBottomRef.current || latestIsOwn) scrollToBottom()
  }, [latestId, latestIsOwn])

  useLayoutEffect(() => {
    if (atBottomRef.current) scrollToBottom()
  }, [layoutKey])

  // A taller compose box shrinks the message area, so keep the last message in view.
  useEffect(() => {
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (atBottomRef.current) scrollToBottom()
    })
    observer.observe(scrollRef.current!)
    return () => observer.disconnect()
  }, [])

  function handleScroll() {
    const element = scrollRef.current!
    const distance = element.scrollHeight - element.scrollTop - element.clientHeight
    atBottomRef.current = distance < NEAR_BOTTOM_PX
    if (atBottomRef.current) setLeftAt(null)
    else setLeftAt((old) => old ?? latestId)
  }

  // Call before adding the user's own message, so the next render scrolls down to it.
  function follow() {
    atBottomRef.current = true
    setLeftAt(null)
  }

  return { scrollRef, handleScroll, scrollToBottom, follow, hasNew }
}
