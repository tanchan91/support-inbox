const MINUTE = 60
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

// At most two units, because nobody compares waiting times of days by the minute.
export function formatDuration(seconds: number): string {
  const minutes = Math.round(seconds / MINUTE)
  if (minutes < 1) return 'dưới 1 phút'
  if (minutes < 60) return `${minutes} phút`
  if (minutes < 24 * 60) return join(Math.floor(minutes / 60), 'giờ', minutes % 60, 'phút')
  const hours = Math.round(seconds / HOUR)
  return join(Math.floor(hours / 24), 'ngày', hours % 24, 'giờ')
}

function join(big: number, bigUnit: string, small: number, smallUnit: string) {
  return small ? `${big} ${bigUnit} ${small} ${smallUnit}` : `${big} ${bigUnit}`
}

const STEPS = [1, 2, 5, 10, 15, 30].map((n) => n * MINUTE).concat(
  [1, 2, 3, 6, 12].map((n) => n * HOUR),
  [1, 2, 5, 10, 20, 30].map((n) => n * DAY),
)

// Axis ticks from 0 up to at least max, on round clock values: 15 minutes or 6 hours, never 2.78 hours.
export function durationTicks(max: number): number[] {
  const step = STEPS.find((value) => max <= value * 4) ?? Math.ceil(max / 4 / DAY) * DAY
  const count = Math.max(1, Math.ceil(max / step))
  return Array.from({ length: count + 1 }, (_, index) => index * step)
}
