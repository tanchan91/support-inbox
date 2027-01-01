export type TextPart = { text: string; href?: string }

// Chỉ nhận http/https, nên "javascript:" và các giao thức khác luôn là chữ thường.
const URL_PATTERN = /\bhttps?:\/\/[^\s<>"'`]+/gi
const TRAILING = /[.,;:!?\]}…]$/

function trimUrl(url: string): string {
  // Dấu ")" cuối chỉ thuộc về link khi bên trong link có "(".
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
