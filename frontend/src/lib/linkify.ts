export type TextPart = { text: string; href?: string }

// Only http and https are matched as links, so "javascript:" and other schemes always stay plain text.
const URL_PATTERN = /\bhttps?:\/\/[^\s<>"'`]+/gi
const TRAILING = /[.,;:!?\]}…]$/

function trimUrl(url: string): string {
  // A trailing ")" belongs to the link only when the link contains a "(".
  while (TRAILING.test(url) || (url.endsWith(')') && !url.includes('('))) {
    url = url.slice(0, -1)
  }
  return url
}

export function splitLinks(text: string): TextPart[] {
  const parts: TextPart[] = []
  let end = 0
  for (const match of text.matchAll(URL_PATTERN)) {
    const url = trimUrl(match[0])
    if (url.endsWith('//')) continue
    if (match.index > end) parts.push({ text: text.slice(end, match.index) })
    parts.push({ text: url, href: url })
    end = match.index + url.length
  }
  if (end < text.length) parts.push({ text: text.slice(end) })
  return parts
}
