import { createContext, useContext } from 'react'

export const ConnectedContext = createContext(false)

// Đang nối thì polling chỉ để phòng sự kiện bị lỡ; mất nối thì polling là nguồn cập nhật chính.
export function usePollInterval(): number {
  return useContext(ConnectedContext) ? 60_000 : 5000
}
