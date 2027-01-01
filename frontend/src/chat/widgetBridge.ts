import { useEffect, useRef, useState } from 'react'
import type { ChatMessage } from './api'

export const isEmbedded = window.parent !== window

// widget.js passes the host page's origin so both sides can check who they are talking to.
const hostOrigin = new URLSearchParams(window.location.search).get('host') ?? window.location.origin

export function tellWidget(type: 'ready' | 'close' | 'unread') {
  if (isEmbedded) window.parent.postMessage({ source: 'support-chat', type }, hostOrigin)
}

// Talks to widget.js: focus the chat when it opens, and report agent replies that arrive while it is closed.
export function useWidgetBridge(messages: ChatMessage[] | undefined) {
  const [isOpen, setOpen] = useState(true)
  const seenRef = useRef<string | null>(null)
  // Empty string: loaded, but no agent reply yet. Undefined: not loaded.
  const latestAgentId = messages && (messages.findLast((message) => message.from === 'agent')?.id ?? '')

  useEffect(() => {
    if (!isEmbedded) return
    function onMessage(event: MessageEvent) {
      if (event.source !== window.parent || event.origin !== hostOrigin) return
      if (event.data?.source !== 'support-widget') return
      setOpen(event.data.type === 'open')
      if (event.data.type === 'open') document.querySelector<HTMLElement>('[data-autofocus]')?.focus()
    }
    // Escape pressed inside the iframe never reaches the host page. A menu or dialog that used
    // the key has already called preventDefault.
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape' && !event.defaultPrevented) tellWidget('close')
    }
    window.addEventListener('message', onMessage)
    window.addEventListener('keydown', onKeyDown)
    tellWidget('ready')
    return () => {
      window.removeEventListener('message', onMessage)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [])

  useEffect(() => {
    if (latestAgentId === undefined) return
    const isNew = seenRef.current !== null && latestAgentId !== '' && latestAgentId !== seenRef.current
    seenRef.current = latestAgentId
    if (isNew && !isOpen) tellWidget('unread')
  }, [latestAgentId, isOpen])
}
