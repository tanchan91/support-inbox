import { Check, ChevronDown, ListFilter, Zap } from 'lucide-react'
import type { TicketFilter } from '@/api/types'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/cn'
import { useInboxParams } from './inboxParams'
import { NO_TOPIC_LABEL, TOPIC_LABELS, TOPICS } from './labels'

const ALL = 'all'
const ALL_LABEL = 'Tất cả chủ đề'

export function TicketFilters() {
  const { topic, urgent, setTopic, setUrgent } = useInboxParams()
  const current = !topic ? ALL_LABEL : topic === 'none' ? NO_TOPIC_LABEL : TOPIC_LABELS[topic]

  return (
    <div role="group" aria-label="Lọc ticket" className="mt-2 flex gap-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          {/* An active filter shows in the text, the weight and the border, not only in the colour. */}
          <Button
            className={cn('min-w-0 flex-1 justify-start', topic && 'border-foreground bg-accent font-semibold')}
            aria-label={`Lọc theo chủ đề: ${current}`}
          >
            <ListFilter className="size-4 shrink-0" aria-hidden="true" />
            <span className="min-w-0 flex-1 truncate text-left">{current}</span>
            <ChevronDown className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          <DropdownMenuRadioGroup
            aria-label="Chủ đề"
            value={topic ?? ALL}
            onValueChange={(value) => setTopic(value === ALL ? undefined : (value as TicketFilter['topic']))}
          >
            <DropdownMenuRadioItem value={ALL}>{ALL_LABEL}</DropdownMenuRadioItem>
            {TOPICS.map((value) => (
              <DropdownMenuRadioItem key={value} value={value}>
                {TOPIC_LABELS[value]}
              </DropdownMenuRadioItem>
            ))}
            <DropdownMenuRadioItem value="none">{NO_TOPIC_LABEL}</DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        aria-label="Chỉ ticket gấp"
        aria-pressed={urgent}
        className="aria-pressed:border-foreground aria-pressed:bg-foreground aria-pressed:text-background aria-pressed:hover:bg-foreground/90"
        onClick={() => setUrgent(!urgent)}
      >
        {urgent ? <Check className="size-4" aria-hidden="true" /> : <Zap className="size-4" aria-hidden="true" />}
        Gấp
      </Button>
    </div>
  )
}
