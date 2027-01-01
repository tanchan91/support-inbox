import { EllipsisVertical, LogOut } from 'lucide-react'
import { useRef, useState } from 'react'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { chatApi } from './api'

export function EndChatMenu({ onEnded }: { onEnded: () => void }) {
  const [isConfirming, setConfirming] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  const [isEnding, setEnding] = useState(false)
  const menuButtonRef = useRef<HTMLButtonElement>(null)

  async function end() {
    setError(null)
    setEnding(true)
    try {
      await chatApi.endSession()
      onEnded()
    } catch (failure) {
      setError(failure as Error)
      setEnding(false)
    }
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button ref={menuButtonRef} variant="ghost" size="icon" aria-label="Tuỳ chọn">
            <EllipsisVertical className="size-4" aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => setConfirming(true)}>
            <LogOut className="size-4" aria-hidden="true" />
            Kết thúc trò chuyện
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog
        open={isConfirming}
        onOpenChange={setConfirming}
        title="Kết thúc trò chuyện?"
        returnFocusTo={menuButtonRef}
      >
        <div className="space-y-4 overflow-y-auto p-4">
          <p>Sau khi kết thúc, bạn sẽ không xem lại được lịch sử trò chuyện này trên trình duyệt này.</p>
          {error && <ErrorNotice error={error} />}
          <div className="flex flex-wrap justify-end gap-2">
            <Button onClick={() => setConfirming(false)}>Ở lại</Button>
            <Button variant="primary" disabled={isEnding} onClick={end}>
              Kết thúc
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  )
}
