import { createContext, useContext } from 'react'

export const ConnectedContext = createContext(false)

// While connected, polling is only a safety net for missed events; when disconnected, it is the main source of updates.
export function usePollInterval(): number {
  return useContext(ConnectedContext) ? 60_000 : 5000
}
