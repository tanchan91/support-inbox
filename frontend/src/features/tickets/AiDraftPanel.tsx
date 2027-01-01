import { Check, CircleAlert, FileText, LoaderCircle, PenLine, UserRound } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import type { AiDraft, DraftSource } from '@/api/types'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/cn'
import { useAiDraft, useAiDraftAction, type AiDraftAction } from './queries'

const HANDOFF_REASONS: Record<NonNullable<AiDraft['reason']>, string> = {
  no_source: 'Không có tài liệu nào trả lời được câu này.',
  needs_account: 'Cần tra tài khoản hoặc đơn hàng của khách.',
  complaint: 'Khách đang phàn nàn, nên để người trả lời.',
  other: 'AI không tự trả lời được câu này.',
}

const FAILURES: Record<NonNullable<AiDraft['error']>, string> = {
  quota: 'Đã hết lượt gọi AI miễn phí nên chưa soạn được nháp.',
  unavailable: 'Dịch vụ AI không phản hồi nên chưa soạn được nháp.',
}

// Buttons stay focusable while a request runs: a disabled button would drop keyboard focus.
const BUSY = 'aria-disabled:cursor-default aria-disabled:opacity-50'

type UsableDraft = { id: number; body: string; sources: DraftSource[] }

type Props = {
  ticketId: number
  isOpen: boolean
  replyBody: string
  // The draft already copied into the reply box, which is not offered a second time.
  usedDraftId: number | undefined
  isSending: boolean
  onUse: (draft: UsableDraft) => void
  // The control that had focus has disappeared.
  onFocusLost: () => void
}

// The strip above the reply box. It grows upwards, so the text box never moves when a draft arrives.
export function AiDraftPanel({ ticketId, isOpen, replyBody, usedDraftId, isSending, onUse, onFocusLost }: Props) {
  const current = useAiDraft(ticketId, isOpen)
  const { run, running, error, last } = useAiDraftAction(ticketId)
  const panelRef = useRef<HTMLDivElement>(null)
  const draft = current && current.id !== usedDraftId ? current : null
  const busy = running !== null || isSending

  function act(action: AiDraftAction['action']) {
    if (!draft || busy) return
    const hadFocus = panelRef.current?.contains(document.activeElement)
    run({ action, draftId: draft.id }, () => {
      // Wait for the next frame: the card has been replaced by then.
      requestAnimationFrame(() => {
        if (hadFocus && (document.activeElement === document.body || !document.activeElement)) onFocusLost()
      })
    })
  }

  const errorNotice = draft && error && last?.draftId === draft.id && (
    <ErrorNotice
      className="mt-2 text-xs"
      error={error}
      // A failed card already has its own "Thử lại" button.
      onRetry={draft.status === 'failed' && last.action === 'regenerate' ? undefined : () => act(last.action)}
    />
  )

  return (
    <>
      {/* Always mounted: screen readers only announce changes inside a live region that already exists. */}
      <p role="status" className="sr-only">
        {draft && announcement(draft)}
      </p>
      {/* Only the middle of the card scrolls, so the buttons never leave the screen. */}
      {draft && (
        <div ref={panelRef} className="mb-2 flex max-h-[min(36dvh,22rem)] flex-col">
          {draft.status === 'pending' ? (
            <p className="flex items-center gap-2 px-1 text-xs text-muted-foreground">
              <LoaderCircle className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
              AI đang soạn nháp…
              <Button
                variant="ghost"
                className={cn('ml-auto h-7 px-2 text-xs max-md:h-8', BUSY)}
                aria-disabled={busy}
                onClick={() => act('dismiss')}
              >
                {running === 'dismiss' ? 'Đang bỏ…' : 'Bỏ'}
              </Button>
            </p>
          ) : (
            <section aria-label="Nháp của AI" className="flex min-h-0 flex-col rounded-lg border bg-surface px-3 py-2">
              {draft.status === 'ready' && (
                <ReadyDraft
                  key={draft.id}
                  draft={draft}
                  replyBody={replyBody}
                  running={running}
                  busy={busy}
                  onUse={onUse}
                  onAction={act}
                />
              )}
              {draft.status === 'handoff' && (
                <>
                  <Heading icon={<UserRound className="size-3.5 shrink-0" aria-hidden="true" />}>
                    AI để bạn trả lời câu này
                  </Heading>
                  <Scroll>
                    <p className="mt-1">{HANDOFF_REASONS[draft.reason ?? 'other']}</p>
                    {draft.note && (
                      <p className="mt-0.5 text-xs wrap-anywhere whitespace-pre-wrap text-muted-foreground">
                        Ghi chú: {draft.note}
                      </p>
                    )}
                  </Scroll>
                  <Actions>
                    <DraftActions running={running} busy={busy} onAction={act} />
                  </Actions>
                </>
              )}
              {draft.status === 'failed' && (
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                  <p className="flex min-w-48 flex-1 items-start gap-2">
                    <CircleAlert className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden="true" />
                    <span>
                      <span className="sr-only">AI soạn nháp: </span>
                      {FAILURES[draft.error ?? 'unavailable']}
                    </span>
                  </p>
                  <div className="ml-auto flex gap-1">
                    <DraftActions running={running} busy={busy} onAction={act} regenerateLabel="Thử lại" />
                  </div>
                </div>
              )}
              {errorNotice}
            </section>
          )}
          {draft.status === 'pending' && errorNotice}
        </div>
      )}
    </>
  )
}

function announcement(draft: AiDraft) {
  if (draft.status === 'pending') return 'AI đang soạn nháp'
  if (draft.status === 'ready') return 'AI đã soạn xong nháp, nằm phía trên ô trả lời'
  if (draft.status === 'handoff') return `AI không soạn nháp. ${HANDOFF_REASONS[draft.reason ?? 'other']}`
  return FAILURES[draft.error ?? 'unavailable']
}

function Heading({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <h3 className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
      {icon}
      {children}
    </h3>
  )
}

function Scroll({ children }: { children: ReactNode }) {
  return <div className="min-h-0 overflow-y-auto">{children}</div>
}

function Actions({ children }: { children: ReactNode }) {
  return <div className="mt-2 flex shrink-0 flex-wrap items-center justify-end gap-1">{children}</div>
}

type ActionProps = {
  running: AiDraftAction['action'] | null
  busy: boolean
  onAction: (action: AiDraftAction['action']) => void
}

function DraftActions({ running, busy, onAction, regenerateLabel = 'Soạn lại' }: ActionProps & { regenerateLabel?: string }) {
  return (
    <>
      <Button variant="ghost" className={BUSY} aria-disabled={busy} onClick={() => onAction('dismiss')}>
        {running === 'dismiss' ? 'Đang bỏ…' : 'Bỏ'}
      </Button>
      <Button variant="ghost" className={BUSY} aria-disabled={busy} onClick={() => onAction('regenerate')}>
        {running === 'regenerate' ? 'Đang yêu cầu…' : regenerateLabel}
      </Button>
    </>
  )
}

type ReadyProps = ActionProps & { draft: AiDraft; replyBody: string; onUse: Props['onUse'] }

function ReadyDraft({ draft, replyBody, running, busy, onUse, onAction }: ReadyProps) {
  const body = draft.body ?? ''
  const [asking, setAsking] = useState(false)
  // Nothing to lose when the box is empty or already holds exactly this text.
  const wouldOverwrite = replyBody.trim() !== '' && replyBody !== body
  const confirming = asking && wouldOverwrite
  const useButtonRef = useRef<HTMLButtonElement>(null)
  const keepRef = useRef<HTMLButtonElement>(null)
  const returnFocus = useRef(false)

  useEffect(() => {
    if (confirming) keepRef.current?.focus()
    else if (returnFocus.current) {
      returnFocus.current = false
      useButtonRef.current?.focus()
    }
  }, [confirming])

  function use() {
    onUse({ id: draft.id, body, sources: draft.sources })
  }

  function keep() {
    returnFocus.current = true
    setAsking(false)
  }

  return (
    <>
      <Heading icon={<PenLine className="size-3.5 shrink-0" aria-hidden="true" />}>AI soạn nháp · chưa gửi</Heading>
      <Scroll>
        <DraftText body={body} />
        <Sources sources={draft.sources} />
      </Scroll>
      {confirming ? (
        <div
          role="group"
          aria-label="Xác nhận thay nội dung"
          className="mt-2 flex shrink-0 flex-wrap items-center justify-end gap-1"
          onKeyDown={(event) => event.key === 'Escape' && keep()}
        >
          <p className="mr-auto font-medium">Thay chữ đang viết bằng nháp này?</p>
          <div className="ml-auto flex gap-1">
            <Button ref={keepRef} variant="ghost" onClick={keep}>
              Giữ lại
            </Button>
            <Button className={BUSY} aria-disabled={busy} onClick={() => !busy && use()}>
              Thay bằng nháp
            </Button>
          </div>
        </div>
      ) : (
        <Actions>
          <DraftActions running={running} busy={busy} onAction={onAction} />
          <Button
            ref={useButtonRef}
            className={BUSY}
            aria-disabled={busy}
            onClick={() => {
              if (busy) return
              if (wouldOverwrite) setAsking(true)
              else use()
            }}
          >
            Dùng nháp
          </Button>
        </Actions>
      )}
    </>
  )
}

// Long drafts start clamped, so the conversation stays readable, especially on a phone.
function DraftText({ body }: { body: string }) {
  const [expanded, setExpanded] = useState(false)
  const [clipped, setClipped] = useState(false)
  const ref = useRef<HTMLParagraphElement>(null)
  const id = useId()

  // Whether the text is cut off depends on the width, so measure instead of counting characters.
  useEffect(() => {
    if (expanded) return
    const element = ref.current!
    const measure = () => setClipped(element.scrollHeight > element.clientHeight + 1)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [body, expanded])

  return (
    <>
      <p
        ref={ref}
        id={id}
        className={cn('mt-1 leading-[1.55] wrap-anywhere whitespace-pre-wrap', !expanded && 'line-clamp-2 md:line-clamp-3')}
      >
        {/* Blank lines would waste the few lines of the preview. */}
        {expanded ? body : body.replace(/\n\s*\n/g, '\n')}
      </p>
      {(clipped || expanded) && (
        <button
          type="button"
          aria-expanded={expanded}
          aria-controls={id}
          className="rounded text-xs font-medium text-primary underline-offset-2 hover:underline max-md:py-1.5"
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? 'Thu gọn' : 'Xem cả nháp'}
        </button>
      )}
    </>
  )
}

// Each source is a button that shows the whole passage, as plain text.
function Sources({ sources, label = 'Nguồn' }: { sources: DraftSource[]; label?: string }) {
  const [openId, setOpenId] = useState<string | null>(null)
  const panelId = useId()
  const passageRef = useRef<HTMLDivElement>(null)
  // Braces matter: some browsers return a promise here, which React would take for a cleanup function.
  useEffect(() => {
    passageRef.current?.scrollIntoView({ block: 'nearest' })
  }, [openId])
  const open = sources.find((source) => source.id === openId)
  if (sources.length === 0) return null

  return (
    <div className="mt-2 min-w-0">
      {/* One scrolling row on a phone, to keep the strip short. */}
      <ul aria-label={label} className="flex gap-1 p-0.5 max-md:overflow-x-auto md:flex-wrap">
        {sources.map((source) => (
          <li key={source.id} className="max-w-full shrink-0">
            <button
              type="button"
              aria-expanded={source.id === openId}
              aria-controls={source.id === openId ? panelId : undefined}
              className="flex h-7 max-w-72 items-center gap-1.5 rounded-md border bg-background px-2 text-xs transition-colors duration-150 hover:bg-accent aria-expanded:border-control aria-expanded:bg-accent max-md:h-9"
              onClick={() => setOpenId(source.id === openId ? null : source.id)}
            >
              <FileText className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <span className="truncate">
                {source.title} <span className="text-muted-foreground">· {source.heading}</span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {open && (
        <div
          ref={passageRef}
          id={panelId}
          role="region"
          aria-label={`${open.title}, ${open.heading}`}
          className="mt-1 border-l-2 border-control pl-3 text-xs"
        >
          <p className="font-medium">
            {open.title} · {open.heading}
          </p>
          <p className="mt-0.5 wrap-anywhere whitespace-pre-wrap text-muted-foreground">{open.body}</p>
        </div>
      )}
    </div>
  )
}

// What stays after "Dùng nháp": where the text in the box came from, until it is sent.
export function UsedAiDraft({ sources }: { sources: DraftSource[] }) {
  return (
    <section aria-label="Nguồn của nháp đang sửa" className="mb-2 max-h-[30dvh] overflow-y-auto px-1">
      <h3 className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Check className="size-3.5 shrink-0" aria-hidden="true" />
        Đã chép nháp của AI vào ô trả lời. Kiểm tra trước khi gửi.
      </h3>
      <Sources sources={sources} label="Nguồn của nháp đang sửa" />
    </section>
  )
}
