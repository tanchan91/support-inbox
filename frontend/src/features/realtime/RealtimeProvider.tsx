import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import { RealtimeConnection } from './connection'
import { createTicketInvalidator } from './invalidation'
import { ConnectedContext } from './polling'

// Wraps the signed-in area: mounting opens the WebSocket, signing out (unmount) closes it.
export function RealtimeProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient()
  const [connected, setConnected] = useState(false)

  useEffect(() => {
    const invalidator = createTicketInvalidator(queryClient)
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const connection = new RealtimeConnection(`${protocol}//${window.location.host}/api/ws`, {
      onEvent: invalidator.handle,
      onConnectedChange: setConnected,
    })
    connection.start()
    return () => {
      connection.stop()
      invalidator.dispose()
    }
  }, [queryClient])

  return <ConnectedContext value={connected}>{children}</ConnectedContext>
}
