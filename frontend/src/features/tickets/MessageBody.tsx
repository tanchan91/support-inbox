import { splitLinks } from '@/lib/linkify'

// Content is rendered as React nodes, never as injected HTML.
export function MessageBody({ body }: { body: string }) {
  return splitLinks(body).map((part, index) =>
    part.href ? (
      <a
        key={index}
        href={part.href}
        target="_blank"
        rel="noopener noreferrer"
        className="text-primary underline underline-offset-2"
      >
        {part.text}
      </a>
    ) : (
      part.text
    ),
  )
}
