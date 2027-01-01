const dayFormat = new Intl.DateTimeFormat('vi-VN', { weekday: 'long', day: 'numeric', month: 'numeric' })

// "2027-01-31" names a calendar day. new Date(text) would read it as UTC midnight, which is the day
// before in the Americas.
function parse(date: string) {
  const [year, month, day] = date.split('-').map(Number)
  return new Date(year, month - 1, day)
}

export const formatDay = (date: string) => dayFormat.format(parse(date))

export function formatShortDay(date: string) {
  const day = parse(date)
  return `${day.getDate()}/${day.getMonth() + 1}`
}
