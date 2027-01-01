import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { FakeWebSocket } from '../../test/fakeWebSocket'
import { parseEvent, RealtimeConnection } from './connection'

let connection: RealtimeConnection
const onEvent = vi.fn()
const onConnectedChange = vi.fn()
const count = () => FakeWebSocket.instances.length

beforeEach(() => {
  vi.useFakeTimers()
  vi.spyOn(Math, 'random').mockReturnValue(0)
  onEvent.mockReset()
  onConnectedChange.mockReset()
  connection = new RealtimeConnection('ws://localhost/api/ws', { onEvent, onConnectedChange })
  connection.start()
})

afterEach(() => {
  connection.stop()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

// After a drop, check that the reconnect happens right after delayMs.
function expectRetryAfter(delayMs: number) {
  const before = count()
  FakeWebSocket.last.drop()
  vi.advanceTimersByTime(delayMs - 1)
  expect(count()).toBe(before)
  vi.advanceTimersByTime(1)
  expect(count()).toBe(before + 1)
}

describe('kết nối real time', () => {
  it('chỉ coi là đã nối sau khi nhận ready', () => {
    expect(onConnectedChange).not.toHaveBeenCalled()
    FakeWebSocket.last.receive({ type: 'ready' })
    expect(onConnectedChange).toHaveBeenLastCalledWith(true)
    expect(onEvent).toHaveBeenLastCalledWith({ type: 'ready' })

    FakeWebSocket.last.drop()
    expect(onConnectedChange).toHaveBeenLastCalledWith(false)
  })

  it('chờ 1, 2, 4… tối đa 30 giây và chỉ đặt lại sau ready', () => {
    for (const seconds of [1, 2, 4, 8, 16, 30, 30]) expectRetryAfter(seconds * 1000)

    FakeWebSocket.last.receive({ type: 'ready' })
    expectRetryAfter(1000)
  })

  it('cộng ngẫu nhiên dưới 1 giây', () => {
    vi.mocked(Math.random).mockReturnValue(0.999)
    expectRetryAfter(1999)
  })

  it('stop thì đóng socket và không nối lại nữa', () => {
    FakeWebSocket.last.drop()
    connection.stop()
    window.dispatchEvent(new Event('online'))
    vi.advanceTimersByTime(60_000)
    expect(count()).toBe(1)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('stop khi đang mở thì đóng socket', () => {
    connection.stop()
    expect(FakeWebSocket.last.isClosed).toBe(true)
    expect(FakeWebSocket.last.onclose).toBeNull()
  })

  it('có mạng lại hoặc quay lại tab thì nối ngay, đang nối thì thôi', () => {
    window.dispatchEvent(new Event('online'))
    expect(count()).toBe(1)

    FakeWebSocket.last.drop()
    window.dispatchEvent(new Event('online'))
    expect(count()).toBe(2)

    FakeWebSocket.last.drop()
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    expect(count()).toBe(2)
    visibility.mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    expect(count()).toBe(3)
    // The old scheduled retry was cancelled, so no second socket is opened.
    vi.advanceTimersByTime(60_000)
    expect(count()).toBe(3)
  })

  it('bỏ qua JSON hỏng và loại tin lạ', () => {
    for (const data of ['{', 'null', '5', '{"type":"khac"}', '{"type":"ticket.changed","ticketId":"1"}']) {
      FakeWebSocket.last.receive(data)
    }
    expect(onEvent).not.toHaveBeenCalled()
    expect(parseEvent(new ArrayBuffer(1))).toBeNull()
    expect(parseEvent('{"type":"ticket.changed","ticketId":12}')).toEqual({ type: 'ticket.changed', ticketId: 12 })
  })
})
