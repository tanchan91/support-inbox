import { describe, expect, it } from 'vitest'
import { makeMessage } from '../test/utils'
import { groupMessages } from '@/features/tickets/groupMessages'
import { formatDay, formatRelative, formatStamp } from './time'

// Local time so the results do not depend on the time zone of the machine running the tests.
const at = (month: number, day: number, hour: number, minute = 0, year = 2027) =>
  new Date(year, month - 1, day, hour, minute).toISOString()
const now = new Date(2027, 2, 15, 14, 0).getTime()

describe('thời gian', () => {
  it('thời gian tương đối trong danh sách', () => {
    expect(formatRelative(at(3, 15, 14), now)).toBe('vừa xong')
    expect(formatRelative(at(3, 15, 13, 55), now)).toBe('5 phút')
    expect(formatRelative(at(3, 15, 11), now)).toBe('3 giờ')
    expect(formatRelative(at(3, 14, 23), now)).toBe('Hôm qua')
    expect(formatRelative(at(3, 12, 9), now)).toBe('12 thg 3')
    expect(formatRelative(at(12, 31, 9, 0, 2026), now)).toBe('31 thg 12, 2026')
  })

  it('mốc thời gian trong vùng thông tin', () => {
    expect(formatStamp(at(3, 15, 7, 44), now)).toBe('Hôm nay, 07:44')
    expect(formatStamp(at(3, 14, 7, 44), now)).toBe('Hôm qua, 07:44')
    expect(formatStamp(at(3, 12, 7, 44), now)).toBe('12 thg 3, 07:44')
    expect(formatStamp(at(12, 3, 7, 44, 2026), now)).toBe('3 thg 12, 2026, 07:44')
  })

  it('nhãn ngày trong hội thoại', () => {
    expect(formatDay(at(3, 15, 1), now)).toBe('Hôm nay')
    expect(formatDay(at(3, 14, 1), now)).toBe('Hôm qua')
    expect(formatDay(at(3, 1, 1), now)).toContain('2027')
  })

  it('chia tin nhắn theo ngày và gộp tin liên tiếp trong 5 phút', () => {
    const days = groupMessages(
      [
        makeMessage({ id: '1', createdAt: at(3, 14, 9) }),
        makeMessage({ id: '2', createdAt: at(3, 15, 9, 0) }),
        makeMessage({ id: '3', createdAt: at(3, 15, 9, 4) }),
        makeMessage({ id: '4', createdAt: at(3, 15, 9, 20) }),
        makeMessage({ id: '5', createdAt: at(3, 15, 9, 21), direction: 'outbound', authorName: 'Nhân viên A' }),
      ],
      now,
    )

    expect(days.map((item) => item.day)).toEqual(['Hôm qua', 'Hôm nay'])
    expect(days[1].groups.map((group) => group.map((message) => message.id))).toEqual([['2', '3'], ['4'], ['5']])
  })
})
