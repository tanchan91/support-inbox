const MINUTE = 60_000
const HOUR = 60 * MINUTE

const fullFormat = new Intl.DateTimeFormat('vi-VN', { dateStyle: 'medium', timeStyle: 'short' })
const clockFormat = new Intl.DateTimeFormat('vi-VN', { hour: '2-digit', minute: '2-digit' })
const dayFormat = new Intl.DateTimeFormat('vi-VN', {
  weekday: 'long',
  day: 'numeric',
  month: 'long',
  year: 'numeric',
})

export const formatFull = (iso: string) => fullFormat.format(new Date(iso))
export const formatClock = (iso: string) => clockFormat.format(new Date(iso))

const isSameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString()

function isYesterday(date: Date, now: Date) {
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  return isSameDay(date, yesterday)
}

// Thời gian ngắn gọn cho danh sách: "vừa xong", "5 phút", "3 giờ", "Hôm qua", "12 thg 3".
export function formatRelative(iso: string, now: number): string {
  const date = new Date(iso)
  const today = new Date(now)
  const elapsed = now - date.getTime()
  if (elapsed < MINUTE) return 'vừa xong'
  if (elapsed < HOUR) return `${Math.floor(elapsed / MINUTE)} phút`
  if (isSameDay(date, today)) return `${Math.floor(elapsed / HOUR)} giờ`
  if (isYesterday(date, today)) return 'Hôm qua'
  const short = `${date.getDate()} thg ${date.getMonth() + 1}`
  return date.getFullYear() === today.getFullYear() ? short : `${short}, ${date.getFullYear()}`
}

// Mốc thời gian trong vùng thông tin: "Hôm nay, 07:44", "12 thg 3, 07:44".
export function formatStamp(iso: string, now: number): string {
  const date = new Date(iso)
  const today = new Date(now)
  let day = `${date.getDate()} thg ${date.getMonth() + 1}`
  if (isSameDay(date, today)) day = 'Hôm nay'
  else if (isYesterday(date, today)) day = 'Hôm qua'
  else if (date.getFullYear() !== today.getFullYear()) day += `, ${date.getFullYear()}`
  return `${day}, ${formatClock(iso)}`
}

// Nhãn ngăn cách ngày trong hội thoại.
export function formatDay(iso: string, now: number): string {
  const date = new Date(iso)
  const today = new Date(now)
  if (isSameDay(date, today)) return 'Hôm nay'
  if (isYesterday(date, today)) return 'Hôm qua'
  return dayFormat.format(date)
}
