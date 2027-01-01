export type RealtimeEvent =
  | { type: 'ready' }
  | { type: 'resync' }
  | { type: 'ticket.changed'; ticketId: number }

const FIRST_DELAY_MS = 1000
const MAX_DELAY_MS = 30_000
const JITTER_MS = 1000

// Tin lạ hoặc hỏng thì trả null để bỏ qua: server bản mới có thể gửi thêm loại sự kiện.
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
  if (type === 'ready' || type === 'resync') return { type }
  if (type === 'ticket.changed' && typeof ticketId === 'number') return { type, ticketId }
  return null
}

type Handlers = {
  onEvent: (event: RealtimeEvent) => void
  onConnectedChange: (connected: boolean) => void
}

// Giữ một WebSocket và tự nối lại. Không phụ thuộc React để test được riêng.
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
      // Gỡ handler trước khi đóng, nếu không onclose sẽ hẹn nối lại.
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
        // Chỉ đặt lại ở đây: nối được rồi đứt ngay thì thời gian chờ vẫn phải tăng.
        this.attempts = 0
        this.handlers.onConnectedChange(true)
      }
      this.handlers.onEvent(event)
    }

    // Lỗi nào cũng kết thúc bằng close (kể cả bắt tay bị 401), nên chỉ cần xử lý ở đây.
    socket.onclose = () => {
      this.socket = null
      this.handlers.onConnectedChange(false)
      const delay = Math.min(FIRST_DELAY_MS * 2 ** this.attempts, MAX_DELAY_MS)
      this.attempts += 1
      // Cộng ngẫu nhiên để các trình duyệt không cùng nối lại một lúc khi server khởi động lại.
      this.retryTimer = setTimeout(() => this.connect(), delay + Math.random() * JITTER_MS)
    }
  }

  // Có mạng lại hoặc quay lại tab thì không bắt người dùng đợi hết thời gian chờ.
  private retryNow = () => {
    if (this.retryTimer === undefined || document.visibilityState === 'hidden') return
    clearTimeout(this.retryTimer)
    this.connect()
  }
}
