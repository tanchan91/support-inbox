import {
  useInfiniteQuery,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { toast } from 'sonner'
import { api } from '@/api/client'
import type { Message, TicketStatus } from '@/api/types'
import { usePollInterval } from '@/features/realtime/polling'
import { useDrafts } from './drafts'

export function useTicketList(status: TicketStatus | undefined, q: string) {
  const pollInterval = usePollInterval()
  return useInfiniteQuery({
    queryKey: ['tickets', 'list', status, q],
    queryFn: ({ pageParam }) => api.listTickets({ status, q }, pageParam),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.nextCursor,
    refetchInterval: pollInterval,
    // While typing a search, keep the old results; when the box changes, do not, so tickets from another box are not shown.
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[2] === status ? previous : undefined,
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

export function useSendMessage(ticketId: number) {
  const queryClient = useQueryClient()
  const { clearSentDraft } = useDrafts()
  const mutationKey = ['send', ticketId]

  const mutation = useMutation({
    mutationKey,
    mutationFn: ({ clientMessageId, body }: { clientMessageId: string; body: string }) =>
      api.sendMessage(ticketId, clientMessageId, body),
    // Callbacks declared here still run even if the user has moved on to another ticket.
    onSuccess: ({ message }, { clientMessageId }) => {
      clearSentDraft(ticketId, clientMessageId)
      queryClient.setQueryData<Message[]>(['messages', ticketId], (old) =>
        old && !old.some((item) => item.id === message.id) ? [...old, message] : old,
      )
    },
    // Reload even on error, for example when another agent has just closed the ticket.
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ['messages', ticketId] })
      queryClient.invalidateQueries({ queryKey: ['ticket', ticketId] })
      queryClient.invalidateQueries({ queryKey: ['tickets'] })
      queryClient.invalidateQueries({ queryKey: ['counts'] })
    },
  })

  // Count by mutationKey so the Send button stays disabled when returning to a ticket whose send is still in progress.
  const isSending = useIsMutating({ mutationKey }) > 0
  // Read directly from the cache (synchronously) to block two back-to-back clicks before a re-render.
  const isBusy = () => queryClient.isMutating({ mutationKey }) > 0
  return { send: mutation.mutate, error: mutation.error, isSending, isBusy }
}
