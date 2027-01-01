import {
  useInfiniteQuery,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { api } from '../../api/client'
import type { Message, TicketStatus } from '../../api/types'
import { useDrafts } from './drafts'

// Tuần 1 dùng polling; tuần 2 sẽ thay bằng real time.
const POLL_MS = 5000

export function useTicketList(status: TicketStatus | null) {
  return useInfiniteQuery({
    queryKey: ['tickets', status],
    queryFn: ({ pageParam }) => api.listTickets(status, pageParam),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.nextCursor,
    refetchInterval: POLL_MS,
  })
}

export function useTicket(id: number) {
  return useQuery({
    queryKey: ['ticket', id],
    queryFn: async () => (await api.getTicket(id)).ticket,
    refetchInterval: POLL_MS,
  })
}

export function useMessages(id: number) {
  return useQuery({
    queryKey: ['messages', id],
    queryFn: async () => (await api.listMessages(id)).messages,
    refetchInterval: POLL_MS,
  })
}

export function useSetStatus(id: number) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (status: 'open' | 'closed') => api.setTicketStatus(id, status),
    onSuccess: ({ ticket }) => {
      queryClient.setQueryData(['ticket', id], ticket)
      queryClient.invalidateQueries({ queryKey: ['tickets'] })
    },
  })
}

export function useSendMessage(ticketId: number) {
  const queryClient = useQueryClient()
  const { clearSentDraft } = useDrafts()
  const mutationKey = ['send', ticketId]

  const mutation = useMutation({
    mutationKey,
    mutationFn: ({ clientMessageId, body }: { clientMessageId: string; body: string }) =>
      api.sendMessage(ticketId, clientMessageId, body),
    // Callback khai báo ở đây vẫn chạy dù người dùng đã chuyển sang ticket khác.
    onSuccess: ({ message }, { clientMessageId }) => {
      clearSentDraft(ticketId, clientMessageId)
      queryClient.setQueryData<Message[]>(['messages', ticketId], (old) =>
        old && !old.some((item) => item.id === message.id) ? [...old, message] : old,
      )
    },
    // Cả khi lỗi cũng tải lại: ví dụ ticket vừa bị người khác đóng.
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ['messages', ticketId] })
      queryClient.invalidateQueries({ queryKey: ['ticket', ticketId] })
      queryClient.invalidateQueries({ queryKey: ['tickets'] })
    },
  })

  // Đếm theo mutationKey để nút Gửi vẫn bị khoá khi quay lại ticket đang gửi dở.
  const isSending = useIsMutating({ mutationKey }) > 0
  return { send: mutation.mutate, error: mutation.error, isSending }
}
