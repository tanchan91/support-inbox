import { useState, type FormEvent } from 'react'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { chatApi, type Customer } from './api'
import { ChatHeader } from './ChatHeader'

type Props = {
  // Set when a previous session expired.
  previous?: Customer
  // Text typed before the session expired; it is kept and comes back after the form.
  hasDraft: boolean
  onStarted: (customer: Customer) => void
}

export function IntroForm({ previous, hasDraft, onStarted }: Props) {
  const [name, setName] = useState(previous?.name ?? '')
  const [email, setEmail] = useState(previous?.email ?? '')
  const [error, setError] = useState<Error | null>(null)
  const [isSending, setSending] = useState(false)

  async function handleSubmit(event: FormEvent) {
    event.preventDefault()
    setError(null)
    setSending(true)
    try {
      const { customer } = await chatApi.startSession({ name: name.trim(), email: email.trim() })
      onStarted(customer)
    } catch (failure) {
      setError(failure as Error)
      setSending(false)
    }
  }

  return (
    <>
      <ChatHeader />
      <main className="min-h-0 flex-1 overflow-y-auto px-4 py-6">
        <form onSubmit={handleSubmit} className="mx-auto max-w-sm space-y-4">
          <div>
            <h2 className="text-xl font-semibold">Xin chào!</h2>
            <p className="mt-1 text-muted-foreground">Cho chúng tôi biết bạn là ai để bắt đầu trò chuyện.</p>
          </div>
          {(previous || hasDraft) && (
            <p role="status" className="rounded-md bg-accent px-3 py-2">
              Phiên trò chuyện đã hết hạn.{hasDraft && ' Tin bạn đang viết vẫn được giữ lại.'}
            </p>
          )}
          <label className="block space-y-1">
            <span className="font-medium">Tên của bạn</span>
            <Input
              autoFocus
              data-autofocus
              required
              maxLength={120}
              autoComplete="name"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          <div className="space-y-1">
            <label htmlFor="email" className="block font-medium">
              Email
            </label>
            <Input
              id="email"
              type="email"
              required
              maxLength={254}
              autoComplete="email"
              aria-describedby="email-hint"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
            <p id="email-hint" className="text-xs text-muted-foreground">
              Để nhân viên biết cách liên hệ với bạn khi cần. Câu trả lời vẫn hiện ngay trong khung chat này.
            </p>
          </div>
          {error && <ErrorNotice error={error} />}
          <Button type="submit" variant="primary" size="lg" className="w-full" disabled={isSending}>
            {isSending ? 'Đang bắt đầu…' : 'Bắt đầu trò chuyện'}
          </Button>
        </form>
      </main>
    </>
  )
}
