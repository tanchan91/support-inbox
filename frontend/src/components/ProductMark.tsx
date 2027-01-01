import { cn } from '@/lib/cn'

// Cùng hình với public/favicon.svg: một khay thư.
export function ProductMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" className={cn('size-6 shrink-0', className)}>
      <rect width="24" height="24" rx="6" className="fill-primary" />
      <path
        d="M5.5 13 8 6.5h8l2.5 6.5v4.5h-13zM5.5 13h4a2.5 2.5 0 0 0 5 0h4"
        fill="none"
        strokeWidth="1.6"
        strokeLinejoin="round"
        className="stroke-primary-foreground"
      />
    </svg>
  )
}
