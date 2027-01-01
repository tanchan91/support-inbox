import { CircleAlert } from 'lucide-react'
import { ApiError } from '@/api/request'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/cn'

type Props = { error: Error; onRetry?: () => void; className?: string }

export function ErrorNotice({ error, onRetry, className }: Props) {
  const fields = error instanceof ApiError ? error.fields : undefined
  return (
    <div role="alert" className={cn('flex items-start gap-2 text-destructive', className)}>
      <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <div className="min-w-0 flex-1 wrap-anywhere">
        <p>{error.message}</p>
        {fields && (
          <ul className="text-xs">
            {Object.entries(fields).map(([name, message]) => (
              <li key={name}>
                {name}: {message}
              </li>
            ))}
          </ul>
        )}
      </div>
      {onRetry && (
        <Button className="text-foreground" onClick={onRetry}>
          Thử lại
        </Button>
      )}
    </div>
  )
}
