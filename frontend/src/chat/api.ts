import { request } from '@/api/request'

// Data types, following docs/channels.md
export type Customer = { name: string; email: string }

export type ChatMessage = {
  id: string
  clientMessageId?: string
  from: 'customer' | 'agent'
  authorName: string
  body: string
  createdAt: string
}

export type Chat = { customer: Customer; messages: ChatMessage[]; closed: boolean }

export const chatApi = {
  load: () => request<Chat>('GET', '/chat/messages'),
  startSession: (customer: Customer) => request<{ customer: Customer }>('POST', '/inbound/chat/session', customer),
  endSession: () => request<void>('DELETE', '/inbound/chat/session'),
  send: (clientMessageId: string, body: string) =>
    request<{ status: string }>('POST', '/inbound/chat/messages', { clientMessageId, body }),
}
