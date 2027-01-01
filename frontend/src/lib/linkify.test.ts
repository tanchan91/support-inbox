import { describe, expect, it } from 'vitest'
import { splitLinks } from './linkify'

const links = (text: string) => splitLinks(text).flatMap((part) => part.href ?? [])

describe('tách link', () => {
  it('chỉ nhận http và https, bỏ dấu câu ở cuối', () => {
    expect(links('Xem https://example.com/a?b=1, hoặc (http://example.org).')).toEqual([
      'https://example.com/a?b=1',
      'http://example.org',
    ])
    expect(links('https://vi.wikipedia.org/wiki/A_(b)')).toEqual(['https://vi.wikipedia.org/wiki/A_(b)'])
    expect(links('javascript:alert(1) data:text/html,x ftp://a.b https://')).toEqual([])
  })

  it('ghép các phần lại đúng nguyên văn', () => {
    const text = 'a https://x.vn/b. <img src=x> c'
    expect(splitLinks(text).map((part) => part.text).join('')).toBe(text)
  })
})
