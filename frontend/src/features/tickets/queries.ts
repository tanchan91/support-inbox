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
import { useDrafts } from './drafts'

// Tuần 1 dùng polling; tuần 2 sẽ thay bằng real time.
const POLL_MS = 5000

export function useTicketList(status: TicketStatus | undefined, q: string) {
  return useInfiniteQuery({
    queryKey: ['tickets', 'list', status, q],
    queryFn: ({ pageParam }) => api.listTickets({ status, q }, pageParam),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.nextCursor,
    refetchInterval: POLL_MS,
    // Đang gõ tìm kiếm thì giữ kết quả cũ; đổi hộp thì không, để khỏi hiện ticket của hộp khác.
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[2] === status ? previous : undefined,
  })
}

export function useCustomerTickets(customerEmail: string) {
  return useQuery({
    queryKey: ['tickets', 'customer', customerEmail],
    queryFn: async () => (await api.listTickets({ customerEmail }, null)).tickets,
    refetchInterval: POLL_MS,
  })
}

// Kết quả tìm trên mọi hộp, dùng cho bảng tìm nhanh.
export function useTicketSearch(q: string) {
  return useQuery({
    queryKey: ['tickets', 'search', q],
    queryFn: async () => (await api.listTickets({ q }, null)).tickets,
    placeholderData: (previous) => previous,
  })
}

export function useTicketCounts() {
  return useQuery({
    queryKey: ['counts'],
    queryFn: async () => (await api.ticketCounts()).counts,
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
  const mutation = useMutation({
    mutationFn: (status: 'open' | 'closed') => api.setTicketStatus(id, status),
    onSuccess: ({ ticket }, status) => {
      queryClient.setQueryData(['ticket', id], ticket)
      queryClient.invalidateQueries({ queryKey: ['tickets'] })
      queryClient.invalidateQueries({ queryKey: ['counts'] })
      if (status === 'closed') {
        // Nút trên toast vẫn chạy dù người dùng đã chuyển sang ticket khác.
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
      queryClient.invalidateQueries({ queryKey: ['counts'] })
    },
  })

  // Đếm theo mutationKey để nút Gửi vẫn bị khoá khi quay lại ticket đang gửi dở.
  const isSending = useIsMutating({ mutationKey }) > 0
  // Đọc trực tiếp từ cache (đồng bộ), chặn hai lần bấm liền nhau trước khi kịp render lại.
  const isBusy = () => queryClient.isMutating({ mutationKey }) > 0
  return { send: mutation.mutate, error: mutation.error, isSending, isBusy }
}
