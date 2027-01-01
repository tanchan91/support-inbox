import type { Message } from '@/api/types'

// Which messages get a status line. Failures always show; the rest is kept quiet to avoid noise.
export function deliveryToShow(message: Message, group: Message[], newestOutboundId: string | undefined): boolean {
  switch (message.delivery?.status) {
    case 'failed':
    case 'pending':
      return true
    case 'sent':
      return message.id === newestOutboundId
    case 'unsupported':
      // Once per group is enough: it is a property of the channel, not of one message.
      return message === group.findLast((item) => item.delivery?.status === 'unsupported')
    default:
      return false
  }
}
