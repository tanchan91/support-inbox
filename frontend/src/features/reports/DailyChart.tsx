import { useState } from 'react'
import type { FirstResponseDay } from '@/api/types'
import { cn } from '@/lib/cn'
import { formatDay, formatShortDay } from './day'
import { durationTicks, formatDuration } from './duration'

// One bar per day, as tall as the median wait. Hidden from screen readers: the table below it holds
// the same numbers and can be reached with the keyboard.
export function DailyChart({ days }: { days: FirstResponseDay[] }) {
  const [active, setActive] = useState<number | null>(null)
  const ticks = durationTicks(Math.max(...days.map((day) => day.medianSeconds ?? 0)))
  const top = ticks[ticks.length - 1]
  // About six dates fit on a phone. Counted from the last day, so today is always named.
  const labelEvery = Math.ceil(days.length / 6)
  const activeDay = active === null ? undefined : days[active]

  return (
    <div aria-hidden="true" className="flex gap-2 text-xs text-muted-foreground">
      <div className="relative h-56 w-14 shrink-0">
        {ticks.map((tick) => (
          <span
            key={tick}
            className="absolute right-0 translate-y-1/2 whitespace-nowrap tabular-nums"
            style={{ bottom: `${(tick / top) * 100}%` }}
          >
            {tick === 0 ? '0' : formatDuration(tick)}
          </span>
        ))}
      </div>

      <div className="min-w-0 flex-1">
        <div className="relative h-56" onPointerLeave={() => setActive(null)}>
          {ticks.map((tick) => (
            <div
              key={tick}
              className={cn('absolute inset-x-0 border-t', tick === 0 && 'border-control')}
              style={{ bottom: `${(tick / top) * 100}%` }}
            />
          ))}
          <div className="absolute inset-0 flex">
            {days.map((day, index) => (
              // The whole column reacts, not only the bar: a short bar is hard to hit.
              <div
                key={day.date}
                data-testid="day"
                className={cn('flex min-w-0 flex-1 items-end justify-center', index === active && 'bg-accent')}
                onPointerEnter={() => setActive(index)}
                onPointerDown={() => setActive(index)}
              >
                {day.medianSeconds !== null && (
                  <div
                    className="min-h-0.5 w-[70%] max-w-6 rounded-t-[4px] bg-primary"
                    style={{ height: `${(day.medianSeconds / top) * 100}%` }}
                  />
                )}
              </div>
            ))}
          </div>
          {activeDay && active !== null && (
            <DayTooltip day={activeDay} position={(active + 0.5) / days.length} />
          )}
        </div>
        <div className="mt-2 flex h-4">
          {days.map((day, index) => (
            <span key={day.date} className="flex min-w-0 flex-1 justify-center whitespace-nowrap tabular-nums">
              {(days.length - 1 - index) % labelEvery === 0 && formatShortDay(day.date)}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}

function DayTooltip({ day, position }: { day: FirstResponseDay; position: number }) {
  // Opens towards the middle, so it never leaves the chart.
  const side = position < 0.5 ? { left: `${position * 100}%` } : { right: `${(1 - position) * 100}%` }
  return (
    <div
      className="pointer-events-none absolute top-0 z-10 mx-3 w-max max-w-48 rounded-md bg-foreground px-3 py-2 text-background shadow-md"
      style={side}
    >
      <p className="font-medium">{formatDay(day.date)}</p>
      {day.tickets === 0 && <p>Không có ticket mới</p>}
      {day.medianSeconds !== null && <p>Trung vị: {formatDuration(day.medianSeconds)}</p>}
      {day.p90Seconds !== null && <p>90% trong: {formatDuration(day.p90Seconds)}</p>}
      {day.tickets > 0 && (
        <p>
          Đã trả lời {day.answered}/{day.tickets} ticket
        </p>
      )}
    </div>
  )
}
