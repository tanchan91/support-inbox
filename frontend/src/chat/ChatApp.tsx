import { useQueryClient } from '@tanstack/react-query'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Skeleton } from '@/components/ui/skeleton'
import { RealtimeProvider } from '@/features/realtime/RealtimeProvider'
import type { Chat, Customer } from './api'
import { ChatHeader } from './ChatHeader'
import { Conversation } from './Conversation'
import { EndChatMenu } from './EndChatMenu'
import { IntroForm } from './IntroForm'
import { CHAT_KEY, createChatInvalidator } from './realtime'
import { isSignedOut, useChat, useOutbox } from './useChat'
import { useWidgetBridge } from './widgetBridge'

export function ChatApp() {
  const queryClient = useQueryClient()
  // No polling here: before a session exists there is nothing to poll.
  const chat = useChat(false)
  const outbox = useOutbox(new Set(chat.data?.messages.flatMap((message) => message.clientMessageId ?? [])))
  useWidgetBridge(chat.data?.messages)

  async function handleStarted(customer: Customer) {
    // An older request still in flight would answer 401 and bring the form back.
    await queryClient.cancelQueries({ queryKey: CHAT_KEY })
    outbox.keepFailedOnly()
    queryClient.setQueryData<Chat>(CHAT_KEY, { customer, messages: [], closed: false })
    await queryClient.invalidateQueries({ queryKey: CHAT_KEY })
  }

  function handleEnded() {
    outbox.clear()
    // Forgets the history and asks the server again, which answers 401 and shows the form.
    queryClient.resetQueries({ queryKey: CHAT_KEY })
  }

  if (isSignedOut(chat.error)) {
    return <IntroForm previous={chat.data?.customer} hasDraft={outbox.draft !== ''} onStarted={handleStarted} />
  }

  if (!chat.data) {
    return (
      <>
        <ChatHeader />
        <main className="flex-1 p-4">
          {chat.error ? (
            <ErrorNotice error={chat.error} onRetry={() => chat.refetch()} />
          ) : (
            <div role="status" className="space-y-3">
              <span className="sr-only">Đang tải…</span>
              <Skeleton className="h-10 w-3/5" />
              <Skeleton className="ml-auto h-10 w-2/5" />
            </div>
          )}
        </main>
      </>
    )
  }

  return (
    <RealtimeProvider path="/api/chat/ws" createHandler={createChatInvalidator}>
      <ChatHeader>
        <EndChatMenu onEnded={handleEnded} />
      </ChatHeader>
      <main className="flex min-h-0 flex-1 flex-col bg-surface">
        <Conversation chat={chat.data} outbox={outbox} />
      </main>
    </RealtimeProvider>
  )
}
