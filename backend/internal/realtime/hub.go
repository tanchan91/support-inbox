package realtime

import (
	"errors"
	"sync"
)

// clientBuffer is how many events a client may lag behind before it is considered too
// slow.
const clientBuffer = 16

var (
	errHubClosed = errors.New("hub is closed")
	errTopicFull = errors.New("too many connections")
)

// Hub holds the connected clients. Each one belongs to a topic: agents all share the
// empty topic, a chat customer's topic is their ref.
type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]string
	closed  bool
	active  sync.WaitGroup
}

func NewHub() *Hub {
	// So that both series exist before the first client connects.
	connections.WithLabelValues(audienceAgent)
	connections.WithLabelValues(audienceCustomer)
	return &Hub{clients: map[chan []byte]string{}}
}

// subscribe returns a client's queue; the queue is closed when the client must
// disconnect. The caller must call done after it has closed the connection. A limit of 0
// means the topic can have any number of clients.
func (h *Hub) subscribe(topic string, limit int) (events <-chan []byte, done func(), err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, errHubClosed
	}
	if limit > 0 {
		n := 0
		for _, t := range h.clients {
			if t == topic {
				n++
			}
		}
		if n >= limit {
			return nil, nil, errTopicFull
		}
	}
	ch := make(chan []byte, clientBuffer)
	h.clients[ch] = topic
	h.active.Add(1)
	return ch, func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
		h.active.Done()
	}, nil
}

// broadcast sends to every client.
func (h *Hub) broadcast(event []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		h.deliver(ch, event)
	}
}

// publish sends to the clients of one topic only.
func (h *Hub) publish(topic string, event []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, t := range h.clients {
		if t == topic {
			h.deliver(ch, event)
		}
	}
}

// deliver never blocks: a client with a full queue is dropped so it does not slow down
// the others. It will reconnect and reload the data on its own. h.mu must be held.
func (h *Hub) deliver(ch chan []byte, event []byte) {
	select {
	case ch <- event:
	default:
		delete(h.clients, ch)
		close(ch)
	}
}

func (h *Hub) isEmpty() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients) == 0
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
