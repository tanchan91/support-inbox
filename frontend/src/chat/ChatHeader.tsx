import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { ProductMark } from '@/components/ProductMark'
import { Button } from '@/components/ui/button'
import { isEmbedded, tellWidget } from './widgetBridge'

// children: actions shown before the close button.
export function ChatHeader({ children }: { children?: ReactNode }) {
  return (
    <header className="flex h-14 shrink-0 items-center gap-3 border-b bg-background pr-2 pl-4">
      <ProductMark className="size-8" />
      <div className="min-w-0 flex-1">
        <h1 className="truncate text-base leading-5 font-semibold">Hỗ trợ khách hàng</h1>
        <p className="truncate text-xs text-muted-foreground">Câu trả lời hiện ngay tại đây</p>
      </div>
      {children}
      {isEmbedded && (
        <Button variant="ghost" size="icon" aria-label="Đóng khung chat" onClick={() => tellWidget('close')}>
          <X className="size-4" aria-hidden="true" />
        </Button>
      )}
    </header>
  )
}
