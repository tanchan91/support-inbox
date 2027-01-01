package realtime

import "sync"

// clientBuffer là số sự kiện một client được nợ trước khi bị coi là quá chậm.
const clientBuffer = 16

// Hub phát mỗi sự kiện tới mọi client đang nối.
type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
	closed  bool
	active  sync.WaitGroup
}

func NewHub() *Hub {
	return &Hub{clients: map[chan []byte]struct{}{}}
}

// subscribe trả về hàng chờ của một client; hàng chờ bị đóng khi client phải ngắt.
// Người gọi phải gọi done khi đã đóng xong kết nối. ok là false khi hub đã đóng.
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

// broadcast không bao giờ chờ: client đầy hàng chờ bị loại để không làm chậm
// những client khác. Nó sẽ tự nối lại và tải lại dữ liệu.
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

// Close ngắt mọi client và chờ chúng đóng xong. http.Server.Shutdown không làm
// việc này: kết nối WebSocket đã tách khỏi server.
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
