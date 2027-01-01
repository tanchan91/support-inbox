package realtime

import (
	"testing"
	"time"
)

func TestSlowClientIsDroppedWithoutBlockingOthers(t *testing.T) {
	hub := NewHub()
	slow, slowDone, _ := hub.subscribe()
	fast, fastDone, _ := hub.subscribe()

	// fast đọc ngay từng sự kiện, slow không đọc gì.
	for i := range clientBuffer + 5 {
		hub.broadcast([]byte("x"))
		select {
		case <-fast:
		default:
			t.Fatalf("fast client missed event %d", i)
		}
	}

	n := 0
	for range slow { // vòng lặp kết thúc được nghĩa là hàng chờ đã bị đóng
		n++
	}
	if n != clientBuffer {
		t.Fatalf("slow client had %d queued events", n)
	}
	slowDone()
	fastDone()
}

func TestCloseWaitsForClients(t *testing.T) {
	hub := NewHub()
	events, done, _ := hub.subscribe()
	closed := make(chan struct{})
	go func() {
		hub.Close()
		close(closed)
	}()

	if _, ok := <-events; ok {
		t.Fatal("channel not closed")
	}
	select {
	case <-closed:
		t.Fatal("Close returned before the client finished")
	case <-time.After(20 * time.Millisecond):
	}
	done()
	<-closed

	if _, _, ok := hub.subscribe(); ok {
		t.Fatal("subscribe after Close")
	}
}
