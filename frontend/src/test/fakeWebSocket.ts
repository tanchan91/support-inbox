// Fake WebSocket: it connects nowhere; the test controls incoming messages and disconnects itself.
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

  // The server or the network drops the connection.
  drop() {
    this.isClosed = true
    this.onclose?.()
  }
}
