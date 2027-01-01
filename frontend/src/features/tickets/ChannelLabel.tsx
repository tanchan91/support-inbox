import { AtSign, Globe, Mail, MessageCircle, MessagesSquare } from 'lucide-react'
import { cn } from '@/lib/cn'

// Generic icons, not the brands' logos.
const CHANNELS: Record<string, { label: string; icon: typeof Globe }> = {
  web: { label: 'Web', icon: Globe },
  email: { label: 'Email', icon: Mail },
  facebook: { label: 'Facebook', icon: MessagesSquare },
  zalo: { label: 'Zalo', icon: MessageCircle },
}

export const channelName = (channel: string) => CHANNELS[channel]?.label ?? channel

type Props = { channel: string; className?: string; labelClassName?: string }

export function ChannelLabel({ channel, className, labelClassName }: Props) {
  const { label, icon: Icon } = CHANNELS[channel] ?? { label: channel, icon: AtSign }
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1', className)} title={label}>
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
      <span className={cn('truncate', labelClassName)}>{label}</span>
    </span>
  )
}
