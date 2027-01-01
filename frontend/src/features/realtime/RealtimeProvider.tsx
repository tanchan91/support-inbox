import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import { RealtimeConnection, type RealtimeEvent } from './connection'
import { ConnectedContext } from './polling'

type Props = {
  path: string
  // Must be a module-level function: a new function on every render would reconnect every time.
  createHandler: (queryClient: QueryClient) => { handle: (event: RealtimeEvent) => void; dispose: () => void }
  children: ReactNode
}

// Wraps an area that needs live updates: mounting opens the WebSocket, unmounting (signing out) closes it.
export function RealtimeProvider({ path, createHandler, children }: Props) {
  const queryClient = useQueryClient()
  const [connected, setConnected] = useState(false)

  useEffect(() => {
    const handler = createHandler(queryClient)
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const connection = new RealtimeConnection(`${protocol}//${window.location.host}${path}`, {
      onEvent: handler.handle,
      onConnectedChange: setConnected,
    })
    connection.start()
    return () => {
      connection.stop()
      handler.dispose()
    }
  }, [queryClient, path, createHandler])

  return <ConnectedContext value={connected}>{children}</ConnectedContext>
}
