// WebSocket giả: không kết nối đi đâu, test tự điều khiển tin đến và việc đứt kết nối.
export class FakeWebSocket {
  static instances: FakeWebSocket[] = []

  readonly url: string
  isClosed = false
  onmessage: ((event: { data: unknown }) => void) | null = null
  onclose: (() => void) | null = null

  constructor(url: string) {
    this.url = url
    FakeWebSocket.instances.push(this)
  }

  static get last() {
    return FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
  }

  close() {
    this.isClosed = true
  }

  receive(event: unknown) {
    this.onmessage?.({ data: typeof event === 'string' ? event : JSON.stringify(event) })
  }

  // Server hoặc mạng làm đứt kết nối.
  drop() {
    this.isClosed = true
    this.onclose?.()
  }
}
