import type { FormEvent } from 'react'
import { ErrorNotice } from '../ErrorNotice'
import { useDrafts } from './drafts'
import { useSendMessage } from './queries'

export function ReplyBox({ ticketId }: { ticketId: number }) {
  const { drafts, saveDraft } = useDrafts()
  const { send, error, isSending } = useSendMessage(ticketId)
  const draft = drafts[ticketId] ?? { body: '' }
  const canSend = draft.body.trim() !== '' && !isSending

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    if (!canSend) return
    // randomUUID chỉ có trong secure context (HTTPS hoặc localhost).
    const attempt =
      draft.attempt?.body === draft.body
        ? draft.attempt
        : { clientMessageId: crypto.randomUUID(), body: draft.body }
    saveDraft(ticketId, { body: draft.body, attempt })
    send(attempt)
  }

  return (
    <form className="reply" onSubmit={handleSubmit}>
      {error && <ErrorNotice error={error} />}
      <label htmlFor="reply">Nội dung trả lời</label>
      <textarea
        id="reply"
        rows={4}
        value={draft.body}
        readOnly={isSending}
        onChange={(event) => saveDraft(ticketId, { ...draft, body: event.target.value })}
      />
      <button type="submit" className="primary" disabled={!canSend}>
        {isSending ? 'Đang gửi…' : 'Gửi'}
      </button>
    </form>
  )
}
