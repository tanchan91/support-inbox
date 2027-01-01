import { SendHorizontal } from 'lucide-react'
import type { FormEvent, KeyboardEvent, Ref } from 'react'
import TextareaAutosize from 'react-textarea-autosize'
import { Button } from '@/components/ui/button'

type Props = {
  ref: Ref<HTMLTextAreaElement>
  value: string
  onChange: (value: string) => void
  onSend: () => void
}

export function Composer({ ref, value, onChange, onSend }: Props) {
  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    onSend()
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.shiftKey) return
    // Enter while the Vietnamese input method is composing only confirms the word.
    // Safari reports that case with keyCode 229 instead of isComposing.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    event.preventDefault()
    if (!event.repeat) onSend()
  }

  return (
    <form onSubmit={handleSubmit} className="shrink-0 border-t bg-background p-3">
      <div className="mx-auto flex max-w-[640px] items-end gap-2">
        <div className="min-w-0 flex-1 rounded-lg border border-control focus-within:outline-2 focus-within:outline-primary">
          <TextareaAutosize
            ref={ref}
            autoFocus
            data-autofocus
            aria-label="Tin nhắn của bạn"
            placeholder="Nhập tin nhắn…"
            maxRows={5}
            maxLength={10000}
            enterKeyHint="send"
            className="block w-full resize-none bg-transparent px-3 py-2 outline-none placeholder:text-muted-foreground max-md:text-base"
            value={value}
            onChange={(event) => onChange(event.target.value)}
            onKeyDown={handleKeyDown}
          />
        </div>
        <Button type="submit" variant="primary" size="icon" aria-label="Gửi" disabled={value.trim() === ''}>
          <SendHorizontal className="size-4" aria-hidden="true" />
        </Button>
      </div>
    </form>
  )
}
