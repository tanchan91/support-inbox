import { SendHorizontal } from 'lucide-react'
import { useRef, type FormEvent, type KeyboardEvent } from 'react'
import TextareaAutosize from 'react-textarea-autosize'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/kbd'
import { useShortcuts } from '@/hooks/useShortcuts'
import { MOD_KEY } from '@/lib/platform'
import { AiDraftPanel, UsedAiDraft } from './AiDraftPanel'
import { useDrafts } from './drafts'
import { useSendMessage } from './queries'

export function ReplyBox({ ticketId, isOpen }: { ticketId: number; isOpen: boolean }) {
  const { drafts, saveDraft } = useDrafts()
  const { send, error, isSending, isBusy } = useSendMessage(ticketId)
  const draft = drafts[ticketId] ?? { body: '' }
  const canSend = draft.body.trim() !== '' && !isSending
  const inputRef = useRef<HTMLTextAreaElement>(null)

  useShortcuts({ r: () => inputRef.current?.focus() })

  function submit() {
    if (!canSend || isBusy()) return
    // randomUUID is only available in a secure context (HTTPS or localhost).
    const clientMessageId =
      draft.attempt?.body === draft.body ? draft.attempt.clientMessageId : crypto.randomUUID()
    const attempt = { clientMessageId, body: draft.body, draftId: draft.aiDraft?.id }
    saveDraft(ticketId, { ...draft, attempt })
    send(attempt)
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    submit()
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey)) return
    // The Vietnamese input method is still composing text, or the key is held down: do not send.
    if (event.nativeEvent.isComposing || event.repeat) return
    event.preventDefault()
    submit()
  }

  return (
    <form onSubmit={handleSubmit} className="shrink-0 overflow-hidden border-t bg-background px-2 py-3 [scrollbar-gutter:stable_both-edges] md:px-4">
      {/* Same 760px column and same margins as the message area above. */}
      <div className="mx-auto max-w-[760px]">
        <AiDraftPanel
          ticketId={ticketId}
          isOpen={isOpen}
          replyBody={draft.body}
          usedDraftId={draft.aiDraft?.id}
          isSending={isSending}
          onUse={({ id, body, sources }) => {
            saveDraft(ticketId, { ...draft, body, aiDraft: { id, sources } })
            inputRef.current?.focus()
          }}
          onFocusLost={() => inputRef.current?.focus()}
        />
        {draft.aiDraft && <UsedAiDraft key={draft.aiDraft.id} sources={draft.aiDraft.sources} />}
        {error && <ErrorNotice className="mb-2" error={error} onRetry={canSend ? submit : undefined} />}
        <div className="rounded-lg border border-control focus-within:outline-2 focus-within:outline-primary">
          <TextareaAutosize
            ref={inputRef}
            aria-label="Nội dung trả lời"
            placeholder="Viết trả lời…"
            minRows={2}
            maxLength={10000}
            className="block max-h-[calc(40dvh-4rem)] w-full resize-none bg-transparent px-3 pt-2 outline-none placeholder:text-muted-foreground max-md:text-base"
            value={draft.body}
            readOnly={isSending}
            onChange={(event) => {
              const body = event.target.value
              // An emptied box no longer holds anything of the AI draft.
              saveDraft(ticketId, { ...draft, body, aiDraft: body.trim() ? draft.aiDraft : undefined })
            }}
            onKeyDown={handleKeyDown}
          />
          <div className="flex items-center justify-end gap-3 p-2">
            <span className="flex items-center gap-1 text-xs text-muted-foreground max-md:hidden">
              <Kbd>{MOD_KEY}</Kbd>
              <Kbd>Enter</Kbd>
              để gửi
            </span>
            <Button type="submit" variant="primary" disabled={!canSend}>
              <SendHorizontal className="size-4" aria-hidden="true" />
              {isSending ? 'Đang gửi…' : 'Gửi trả lời'}
            </Button>
          </div>
        </div>
      </div>
    </form>
  )
}
