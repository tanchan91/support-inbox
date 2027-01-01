export type RealtimeEvent =
  | { type: 'ready' }
  | { type: 'resync' }
  | { type: 'ticket.changed'; ticketId: number }
  // Customer chat only: it has one conversation, so no id is needed.
  | { type: 'changed' }

const FIRST_DELAY_MS = 1000
const MAX_DELAY_MS = 30_000
const JITTER_MS = 1000

// An unknown or malformed message returns null so it is ignored: a newer server may send more event types.
export function parseEvent(data: unknown): RealtimeEvent | null {
  if (typeof data !== 'string') return null
  let value: unknown
  try {
    value = JSON.parse(data)
  } catch {
    return null
  }
  if (typeof value !== 'object' || value === null) return null

  const { type, ticketId } = value as { type?: unknown; ticketId?: unknown }
  if (type === 'ready' || type === 'resync' || type === 'changed') return { type }
  if (type === 'ticket.changed' && typeof ticketId === 'number') return { type, ticketId }
  return null
}

type Handlers = {
  onEvent: (event: RealtimeEvent) => void
  onConnectedChange: (connected: boolean) => void
}

// Keeps one WebSocket and reconnects by itself. No React dependency, so it can be tested on its own.
export class RealtimeConnection {
  private socket: WebSocket | null = null
  private retryTimer: ReturnType<typeof setTimeout> | undefined
  private attempts = 0
  private readonly url: string
  private readonly handlers: Handlers

  constructor(url: string, handlers: Handlers) {
    this.url = url
    this.handlers = handlers
  }

  start() {
    window.addEventListener('online', this.retryNow)
    document.addEventListener('visibilitychange', this.retryNow)
    this.connect()
  }

  stop() {
    window.removeEventListener('online', this.retryNow)
    document.removeEventListener('visibilitychange', this.retryNow)
    clearTimeout(this.retryTimer)
    this.retryTimer = undefined
    if (this.socket) {
      // Remove the handlers before closing, otherwise onclose would schedule a reconnect.
      this.socket.onmessage = null
      this.socket.onclose = null
      this.socket.close()
      this.socket = null
    }
  }

  private connect() {
    this.retryTimer = undefined
    const socket = new WebSocket(this.url)
    this.socket = socket

    socket.onmessage = (message) => {
      const event = parseEvent(message.data)
      if (!event) return
      if (event.type === 'ready') {
        // Reset only here: if the connection drops right after it opens, the wait time must still grow.
        this.attempts = 0
        this.handlers.onConnectedChange(true)
      }
      this.handlers.onEvent(event)
    }

    // Every error ends with close (even a handshake rejected with 401), so it is handled here only.
    socket.onclose = () => {
      this.socket = null
      this.handlers.onConnectedChange(false)
      const delay = Math.min(FIRST_DELAY_MS * 2 ** this.attempts, MAX_DELAY_MS)
      this.attempts += 1
      // Add randomness so browsers do not all reconnect at once when the server restarts.
      this.retryTimer = setTimeout(() => this.connect(), delay + Math.random() * JITTER_MS)
    }
  }

  // When the network comes back or the user returns to the tab, do not make them wait out the full delay.
  private retryNow = () => {
    if (this.retryTimer === undefined || document.visibilityState === 'hidden') return
    clearTimeout(this.retryTimer)
    this.connect()
  }
}
