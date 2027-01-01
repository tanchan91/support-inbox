import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router'
import { api } from '@/api/client'

export const PERIODS = [7, 30, 90]
const DEFAULT_PERIOD = 30

// The period and the channel live in the URL, like the filters of the inbox.
export function useReportParams() {
  const [params, setParams] = useSearchParams()
  const days = PERIODS.find((value) => String(value) === params.get('days')) ?? DEFAULT_PERIOD
  const raw = params.get('channel')
  // A hand-edited value is ignored rather than sent to the API, which would answer 400.
  const channel = raw && /^[a-z0-9_-]{1,32}$/.test(raw) ? raw : null

  function update(key: string, value: string | null) {
    setParams(
      (old) => {
        const next = new URLSearchParams(old)
        if (value) next.set(key, value)
        else next.delete(key)
        return next
      },
      { replace: true },
    )
  }

  return {
    days,
    channel,
    setDays: (value: number) => update('days', value === DEFAULT_PERIOD ? null : String(value)),
    setChannel: (value: string | null) => update('channel', value),
  }
}

// Reloads once a minute and ignores real-time events: on a busy day those would run the heaviest
// query of the system every second, for a number that hardly moves.
export function useFirstResponse(days: number, channel: string | null) {
  return useQuery({
    queryKey: ['reports', 'first-response', days, channel],
    queryFn: async () => (await api.firstResponse(days, channel)).report,
    refetchInterval: 60_000,
    placeholderData: (previous) => previous,
  })
}
