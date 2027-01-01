package realtime

import "sync"

// clientBuffer is how many events a client may lag behind before it is considered too
// slow.
const clientBuffer = 16

// Hub broadcasts every event to all connected clients.
type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
	closed  bool
	active  sync.WaitGroup
}

func NewHub() *Hub {
	return &Hub{clients: map[chan []byte]struct{}{}}
}

// subscribe returns a client's queue; the queue is closed when the client must
// disconnect. The caller must call done after it has closed the connection. ok is false
// when the hub is closed.
func (h *Hub) subscribe() (events <-chan []byte, done func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, false
	}
	ch := make(chan []byte, clientBuffer)
	h.clients[ch] = struct{}{}
	h.active.Add(1)
	return ch, func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
		h.active.Done()
	}, true
}

// broadcast never blocks: a client with a full queue is dropped so it does not slow
// down the others. It will reconnect and reload the data on its own.
func (h *Hub) broadcast(event []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- event:
		default:
			delete(h.clients, ch)
			close(ch)
		}
	}
}

func (h *Hub) isClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

// Close disconnects all clients and waits for them to finish closing.
// http.Server.Shutdown does not do this: WebSocket connections are detached from the
// server.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for ch := range h.clients {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
	h.active.Wait()
}
