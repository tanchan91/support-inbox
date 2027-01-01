import { QueryClient, QueryObserver, type QueryKey } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createTicketInvalidator } from './invalidation'

const KEYS = [
  ['tickets', 'list', 'open', ''],
  ['tickets', 'customer', 'khach@example.com'],
  ['counts'],
  ['ticket', 1],
  ['messages', 1],
  ['ticket', 2],
  ['messages', 2],
  ['me'],
  ['ai-draft', 1],
  ['ai-draft', 2],
]

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

// Queries the screen is using; each server call takes 100 ms.
function observe(queryClient: QueryClient, queryKey: QueryKey) {
  let version = 0
  const queryFn = vi.fn(() => {
    const result = ++version
    return new Promise<number>((resolve) => setTimeout(() => resolve(result), 100))
  })
  new QueryObserver(queryClient, { queryKey, queryFn }).subscribe(() => {})
  return queryFn
}

async function setup() {
  const queryClient = new QueryClient()
  const fetches = KEYS.map((key) => observe(queryClient, key))
  await vi.advanceTimersByTimeAsync(100)
  fetches.forEach((fetch) => fetch.mockClear())
  const calls = () => fetches.map((fetch) => fetch.mock.calls.length)
  return { queryClient, invalidator: createTicketInvalidator(queryClient), calls }
}

describe('tải lại theo sự kiện', () => {
  it('ticket.changed tải lại danh sách, số lượng và đúng ticket đó', async () => {
    const { invalidator, calls } = await setup()
    invalidator.handle({ type: 'ticket.changed', ticketId: 1 })
    await vi.advanceTimersByTimeAsync(300)
    expect(calls()).toEqual([1, 1, 1, 1, 1, 0, 0, 0, 1, 0])
  })

  it.each(['ready', 'resync'] as const)('%s tải lại mọi dữ liệu ticket', async (type) => {
    const { invalidator, calls } = await setup()
    invalidator.handle({ type })
    await vi.advanceTimersByTimeAsync(300)
    expect(calls()).toEqual([1, 1, 1, 1, 1, 1, 1, 0, 1, 1])
  })

  it('50 sự kiện dồn dập chỉ tải lại một lần', async () => {
    const { invalidator, calls } = await setup()
    for (let i = 0; i < 50; i++) invalidator.handle({ type: 'ticket.changed', ticketId: 1 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(calls()).toEqual([1, 1, 1, 1, 1, 0, 0, 0, 1, 0])
  })

  it('sự kiện đến khi đang tải thì tải thêm đúng một đợt sau đó', async () => {
    const { queryClient, invalidator, calls } = await setup()
    invalidator.handle({ type: 'ticket.changed', ticketId: 1 })
    await vi.advanceTimersByTimeAsync(200)
    invalidator.handle({ type: 'ticket.changed', ticketId: 2 })
    invalidator.handle({ type: 'ticket.changed', ticketId: 2 })
    await vi.advanceTimersByTimeAsync(1200)
    expect(calls()).toEqual([2, 2, 2, 1, 1, 1, 1, 0, 1, 1])
    expect(queryClient.getQueryData(['counts'])).toBe(3)
  })

  it('tin đến liên tục thì danh sách tải lại mỗi giây một lần, hội thoại đang mở vẫn tải ngay', async () => {
    const { invalidator, calls } = await setup()
    const [list, messages] = [0, 4]
    // Ticket 9 is not on screen.
    for (let i = 0; i < 50; i++) {
      invalidator.handle({ type: 'ticket.changed', ticketId: 9 })
      await vi.advanceTimersByTimeAsync(100)
    }
    // At 150 ms, then every second until 4150 ms.
    expect(calls()[list]).toBe(5)
    expect(calls()[messages]).toBe(0)

    invalidator.handle({ type: 'ticket.changed', ticketId: 1 })
    await vi.advanceTimersByTimeAsync(150)
    expect(calls()[messages]).toBe(1)
  })

  it('lần tải đầu đang chạy thì vẫn lấy được dữ liệu mới', async () => {
    const queryClient = new QueryClient()
    const fetch = observe(queryClient, ['messages', 1])
    const invalidator = createTicketInvalidator(queryClient)
    // The event arrives before the first request (which takes 100 ms) returns.
    invalidator.handle({ type: 'resync' })
    await vi.advanceTimersByTimeAsync(50)
    await vi.advanceTimersByTimeAsync(1000)
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(queryClient.getQueryData(['messages', 1])).toBe(2)
  })

  it('dispose thì huỷ đợt đang chờ', async () => {
    const { invalidator, calls } = await setup()
    invalidator.handle({ type: 'ready' })
    invalidator.dispose()
    await vi.advanceTimersByTimeAsync(1000)
    expect(calls().every((count) => count === 0)).toBe(true)
  })
})
