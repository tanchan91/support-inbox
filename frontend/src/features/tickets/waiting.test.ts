import { describe, expect, it } from 'vitest'
import { makeMessage } from '../../test/utils'
import { waitingLabel } from './waiting'

const now = Date.parse('2027-01-01T10:00:00Z')
const inbound = (createdAt: string) => makeMessage({ createdAt })
const outbound = (createdAt: string) => makeMessage({ createdAt, direction: 'outbound' })

describe('thời gian khách chờ', () => {
  it('tính từ tin đầu tiên chưa được trả lời', () => {
    const messages = [
      inbound('2027-01-01T06:00:00Z'),
      outbound('2027-01-01T07:00:00Z'),
      inbound('2027-01-01T09:51:00Z'),
      inbound('2027-01-01T09:59:00Z'),
    ]
    expect(waitingLabel(messages, now)).toBe('chờ 9 phút')
  })

  it('đổi đơn vị theo độ dài', () => {
    expect(waitingLabel([inbound('2027-01-01T09:59:30Z')], now)).toBe('chờ dưới 1 phút')
    expect(waitingLabel([inbound('2027-01-01T07:00:00Z')], now)).toBe('chờ 3 giờ')
    expect(waitingLabel([inbound('2026-12-30T07:00:00Z')], now)).toBe('chờ 2 ngày')
  })

  it('không hiện gì khi đã trả lời, chưa có tin hoặc chưa tải', () => {
    expect(waitingLabel([inbound('2027-01-01T08:00:00Z'), outbound('2027-01-01T09:00:00Z')], now)).toBeNull()
    expect(waitingLabel([], now)).toBeNull()
    expect(waitingLabel(undefined, now)).toBeNull()
  })
})

describe('tin trả lời gửi lỗi', () => {
  it('không tính là đã trả lời', () => {
    const failed = makeMessage({
      createdAt: '2027-01-01T09:55:00Z',
      direction: 'outbound',
      delivery: { status: 'failed', error: 'rejected' },
    })
    expect(waitingLabel([inbound('2027-01-01T09:51:00Z'), failed], now)).toBe('chờ 9 phút')
  })
})
