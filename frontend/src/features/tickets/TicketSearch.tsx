import { Search, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Kbd } from '@/components/ui/kbd'
import { useShortcuts } from '@/hooks/useShortcuts'
import { useInboxParams } from './inboxParams'

const DEBOUNCE_MS = 250

export function TicketSearch() {
  const { q, setQuery } = useInboxParams()
  const [text, setText] = useState(q)
  const [seenQ, setSeenQ] = useState(q)
  const inputRef = useRef<HTMLInputElement>(null)

  // When the URL changes from outside (back button, opened link), the search box follows it.
  if (q !== seenQ) {
    setSeenQ(q)
    setText(q)
  }

  useEffect(() => {
    if (text === q) return
    const timer = setTimeout(() => setQuery(text), DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [text, q, setQuery])

  useShortcuts({ '/': () => inputRef.current?.focus() })

  function clear() {
    setText('')
    setQuery('')
    inputRef.current?.focus()
  }

  return (
    <div className="relative">
      <Search
        className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
        aria-hidden="true"
      />
      <Input
        ref={inputRef}
        type="search"
        aria-label="Tìm trong hộp này"
        placeholder="Tìm tên, email, tiêu đề"
        maxLength={100}
        className="px-9 [&::-webkit-search-cancel-button]:appearance-none"
        value={text}
        onChange={(event) => setText(event.target.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Escape' || event.nativeEvent.isComposing) return
          if (text) clear()
          else inputRef.current?.blur()
        }}
      />
      {text ? (
        <Button
          variant="ghost"
          size="icon"
          className="absolute top-1/2 right-0.5 -translate-y-1/2"
          aria-label="Xoá tìm kiếm"
          onClick={clear}
        >
          <X className="size-4" />
        </Button>
      ) : (
        <span className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 max-md:hidden">
          <Kbd>/</Kbd>
        </span>
      )}
    </div>
  )
}
