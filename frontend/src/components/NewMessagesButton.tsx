import { ArrowDown } from 'lucide-react'
import { Button } from '@/components/ui/button'

export function NewMessagesButton({ onClick }: { onClick: () => void }) {
  return (
    <Button
      className="absolute bottom-3 left-1/2 -translate-x-1/2 animate-rise rounded-full shadow-md"
      onClick={onClick}
    >
      <ArrowDown className="size-4" aria-hidden="true" />
      Tin mới
    </Button>
  )
}
