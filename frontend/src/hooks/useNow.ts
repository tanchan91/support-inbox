import { useEffect, useState } from 'react'

// Thời điểm hiện tại, làm mới định kỳ để "5 phút" không đứng yên.
export function useNow(intervalMs = 30_000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), intervalMs)
    return () => clearInterval(timer)
  }, [intervalMs])
  return now
}
