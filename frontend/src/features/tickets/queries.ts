import {
  useInfiniteQuery,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, ApiError } from '@/api/client'
import type { AiDraft, Delivery, LabelChange, Message, Ticket, TicketFilter } from '@/api/types'
import { usePollInterval } from '@/features/realtime/polling'
import { useDrafts, type SendAttempt } from './drafts'

export function useTicketList(filter: TicketFilter) {
  const pollInterval = usePollInterval()
  return useInfiniteQuery({
    queryKey: ['tickets', 'list', filter],
    queryFn: ({ pageParam }) => api.listTickets(filter, pageParam),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.nextCursor,
    refetchInterval: pollInterval,
    // While typing a search, keep the old results; when the box or a filter changes, do not,
    // so tickets that do not belong to the new view are not shown.
    placeholderData: (previous, previousQuery) => {
      const old = previousQuery?.queryKey[2] as TicketFilter | undefined
      const sameView =
        old && old.status === filter.status && old.topic === filter.topic && old.urgent === filter.urgent
      return sameView ? previous : undefined
    },
  })
}

export function useCustomerTickets(customerEmail: string) {
  const pollInterval = usePollInterval()
  return useQuery({
    queryKey: ['tickets', 'customer', customerEmail],
    queryFn: async () => (await api.listTickets({ customerEmail }, null)).tickets,
    refetchInterval: pollInterval,
  })
}

// Search results across all boxes, used by the quick-search palette.
export function useTicketSearch(q: string) {
  return useQuery({
    queryKey: ['tickets', 'search', q],
    queryFn: async () => (await api.listTickets({ q }, null)).tickets,
    placeholderData: (previous) => previous,
  })
}

export function useTicketCounts() {
  const pollInterval = usePollInterval()
  return useQuery({
    queryKey: ['counts'],
    queryFn: async () => (await api.ticketCounts()).counts,
    refetchInterval: pollInterval,
  })
}

export function useTicket(id: number) {
  const pollInterval = usePollInterval()
  return useQuery({
    queryKey: ['ticket', id],
    queryFn: async () => (await api.getTicket(id)).ticket,
    refetchInterval: pollInterval,
  })
}

export function useMessages(id: number) {
  const pollInterval = usePollInterval()
  return useQuery({
    queryKey: ['messages', id],
    queryFn: async () => (await api.listMessages(id)).messages,
    refetchInterval: pollInterval,
  })
}

const aiDraftKey = (ticketId: number) => ['ai-draft', ticketId]

export function useAiDraft(ticketId: number, isOpen: boolean) {
  const pollInterval = usePollInterval()
  const query = useQuery({
    queryKey: aiDraftKey(ticketId),
    queryFn: async () => (await api.getAiDraft(ticketId)).draft,
    enabled: isOpen,
    refetchInterval: pollInterval,
  })
  // A disabled query still returns what it cached while the ticket was open.
  return isOpen ? (query.data ?? null) : null
}

export type AiDraftAction = { action: 'regenerate' | 'dismiss'; draftId: number }

export function useAiDraftAction(ticketId: number) {
  const queryClient = useQueryClient()
  const mutationKey = ['ai-draft-action', ticketId]
  const queryKey = aiDraftKey(ticketId)

  const mutation = useMutation({
    mutationKey,
    mutationFn: async ({ action, draftId }: AiDraftAction) => {
      if (action === 'regenerate') return (await api.requestAiDraft(ticketId)).draft
      await api.dismissAiDraft(ticketId, draftId)
      return null
    },
    onSuccess: async (result, { draftId }) => {
      // A GET sent before this request would bring the old draft back.
      await queryClient.cancelQueries({ queryKey })
      // Never replace a draft that is newer than the one this answer is about.
      queryClient.setQueryData<AiDraft | null>(queryKey, (old) =>
        old && old.id > (result?.id ?? draftId) ? old : result,
      )
    },
    onError: (error) => {
      // The ticket changed under us: reloading it is the whole answer.
      if (isNotOpen(error)) refreshTicket(queryClient, ticketId)
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey }),
  })

  const isRunning = useIsMutating({ mutationKey }) > 0

  function run(action: AiDraftAction, onDone?: () => void) {
    // Read from the cache so two clicks before a re-render send one request.
    if (queryClient.isMutating({ mutationKey }) > 0) return
    mutation.mutate(action, { onSuccess: onDone })
  }

  const error = mutation.error && !isNotOpen(mutation.error) ? mutation.error : null
  return { run, running: isRunning ? (mutation.variables?.action ?? 'regenerate') : null, error, last: mutation.variables }
}

const isNotOpen = (error: Error) => error instanceof ApiError && error.code === 'ticket_not_open'

export function useSetStatus(id: number) {
  const queryClient = useQueryClient()
  const mutation = useMutation({
    mutationFn: (status: 'open' | 'closed') => api.setTicketStatus(id, status),
    onSuccess: ({ ticket }, status) => {
      queryClient.setQueryData(['ticket', id], ticket)
      queryClient.invalidateQueries({ queryKey: ['tickets'] })
      queryClient.invalidateQueries({ queryKey: ['counts'] })
      if (status === 'closed') {
        // The toast button still works even if the user has moved on to another ticket.
        toast('Đã đóng ticket', {
          description: ticket.subject,
          action: { label: 'Mở lại', onClick: () => mutation.mutate('open') },
        })
      } else {
        toast('Đã mở lại ticket', { description: ticket.subject })
      }
    },
    onError: (error) => toast.error(error.message),
  })
  return mutation
}

// The label fields an optimistic change touches, taken from source.
function pickChanged(change: LabelChange, source: Ticket): Partial<Ticket> {
  return {
    ...(change.topic !== undefined && { topic: source.topic, topicBy: source.topicBy }),
    ...(change.urgent !== undefined && { urgent: source.urgent, urgentBy: source.urgentBy }),
  }
}

export function useSetLabels(ticketId: number) {
  const queryClient = useQueryClient()
  const mutationKey = ['labels', ticketId]
  const queryKey = ['ticket', ticketId]
  const patch = (fields: Partial<Ticket>) =>
    queryClient.setQueryData<Ticket>(queryKey, (old) => old && { ...old, ...fields })

  return useMutation({
    mutationKey,
    // Two quick changes reach the server in the order they were made.
    scope: { id: `labels-${ticketId}` },
    mutationFn: (change: LabelChange) => api.setLabels(ticketId, change),
    onMutate: async (change) => {
      // A GET sent before this change would bring the old labels back.
      await queryClient.cancelQueries({ queryKey })
      const previous = queryClient.getQueryData<Ticket>(queryKey)
      patch({
        ...(change.topic !== undefined && { topic: change.topic, topicBy: 'agent' }),
        ...(change.urgent !== undefined && { urgent: change.urgent, urgentBy: 'agent' }),
      })
      return { previous }
    },
    onError: (error, change, context) => {
      // Only the changed fields go back, so another change made meanwhile is not undone.
      if (context?.previous) patch(pickChanged(change, context.previous))
      toast.error(error.message)
    },
    onSettled: () => {
      // While another change is still waiting, reloading would briefly undo it on screen.
      if (queryClient.isMutating({ mutationKey }) > 1) return
      return Promise.all([
        queryClient.invalidateQueries({ queryKey }),
        queryClient.invalidateQueries({ queryKey: ['tickets'] }),
      ])
    },
  })
}

// A reply that is only saved or queued must not be announced as received by the customer.
const REPLY_TOASTS: Record<Delivery['status'], string> = {
  pending: 'Đã lưu trả lời, đang gửi cho khách',
  sent: 'Đã gửi trả lời',
  failed: 'Đã lưu trả lời nhưng gửi không thành công',
  unsupported: 'Đã lưu trả lời, chưa gửi ra ngoài',
}

// Sending or retrying a reply also changes the ticket status, the lists and the counts.
function refreshTicket(queryClient: QueryClient, ticketId: number) {
  queryClient.invalidateQueries({ queryKey: ['messages', ticketId] })
  queryClient.invalidateQueries({ queryKey: ['ticket', ticketId] })
  queryClient.invalidateQueries({ queryKey: aiDraftKey(ticketId) })
  queryClient.invalidateQueries({ queryKey: ['tickets'] })
  queryClient.invalidateQueries({ queryKey: ['counts'] })
}

export function useRetryMessage(ticketId: number, messageId: string) {
  const queryClient = useQueryClient()
  const mutationKey = ['retry', ticketId, messageId]
  const mutation = useMutation({
    mutationKey,
    mutationFn: () => api.retryMessage(ticketId, messageId),
    onSuccess: ({ message }) => {
      queryClient.setQueryData<Message[]>(['messages', ticketId], (old) =>
        old?.map((item) => (item.id === message.id ? message : item)),
      )
    },
    onError: (error) => {
      // Someone else already retried it: the refetch below shows the current state.
      if (error instanceof ApiError && error.code === 'not_retryable') return
      toast.error(error.message)
    },
    onSettled: () => refreshTicket(queryClient, ticketId),
  })
  const isRetrying = useIsMutating({ mutationKey }) > 0
  return { retry: () => mutation.mutate(), isRetrying }
}

export function useSendMessage(ticketId: number) {
  const queryClient = useQueryClient()
  const { clearSentDraft } = useDrafts()
  const mutationKey = ['send', ticketId]

  const mutation = useMutation({
    mutationKey,
    mutationFn: ({ clientMessageId, body, draftId }: SendAttempt) =>
      api.sendMessage(ticketId, clientMessageId, body, draftId),
    // Callbacks declared here still run even if the user has moved on to another ticket.
    onSuccess: ({ message }, { clientMessageId }) => {
      clearSentDraft(ticketId, clientMessageId)
      // A reply settles the current AI draft; do not show it again while the reload is on its way.
      queryClient.setQueryData(aiDraftKey(ticketId), null)
      if (message.delivery) toast(REPLY_TOASTS[message.delivery.status])
      queryClient.setQueryData<Message[]>(['messages', ticketId], (old) =>
        old && !old.some((item) => item.id === message.id) ? [...old, message] : old,
      )
    },
    // Reload even on error, for example when another agent has just closed the ticket.
    onSettled: () => refreshTicket(queryClient, ticketId),
  })

  // Count by mutationKey so the Send button stays disabled when returning to a ticket whose send is still in progress.
  const isSending = useIsMutating({ mutationKey }) > 0
  // Read directly from the cache (synchronously) to block two back-to-back clicks before a re-render.
  const isBusy = () => queryClient.isMutating({ mutationKey }) > 0
  return { send: mutation.mutate, error: mutation.error, isSending, isBusy }
}
