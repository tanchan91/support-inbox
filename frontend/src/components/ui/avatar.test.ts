import { describe, expect, it } from 'vitest'
import { customerTone } from './avatar'

describe('màu ảnh chữ cái', () => {
  it('cùng email luôn cùng màu, không phân biệt hoa thường và khoảng trắng', () => {
    expect(customerTone(' Khach@Example.com ')).toBe(customerTone('khach@example.com'))
  })

  it('dùng đủ sáu màu', () => {
    const tones = new Set(Array.from({ length: 60 }, (_, index) => customerTone(`khach${index}@example.com`)))
    expect(tones.size).toBe(6)
  })
})
