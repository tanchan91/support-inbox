package realtime

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

func TestSlowClientIsDroppedWithoutBlockingOthers(t *testing.T) {
	hub := NewHub()
	slow, slowDone, _ := hub.subscribe("", 0)
	fast, fastDone, _ := hub.subscribe("", 0)

	// fast reads each event right away; slow reads nothing.
	for i := range clientBuffer + 5 {
		hub.broadcast([]byte("x"))
		select {
		case <-fast:
		default:
			t.Fatalf("fast client missed event %d", i)
		}
	}

	n := 0
	for range slow { // the loop ending means the queue was closed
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
	events, done, _ := hub.subscribe("", 0)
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

	if _, _, err := hub.subscribe("", 0); err == nil {
		t.Fatal("subscribe after Close")
	}
}

func TestTopicsAndLimit(t *testing.T) {
	hub := NewHub()
	a, aDone, _ := hub.subscribe("a", 2)
	_, secondDone, _ := hub.subscribe("a", 2)
	b, bDone, _ := hub.subscribe("b", 2)
	if _, _, err := hub.subscribe("a", 2); !errors.Is(err, errTopicFull) {
		t.Fatalf("third client of a topic: %v", err)
	}

	hub.publish("a", []byte("x"))
	if len(a) != 1 || len(b) != 0 {
		t.Fatalf("a got %d, b got %d", len(a), len(b))
	}

	// Leaving frees the place.
	secondDone()
	_, thirdDone, err := hub.subscribe("a", 2)
	if err != nil {
		t.Fatal(err)
	}
	thirdDone()
	aDone()
	bDone()
	if !hub.isEmpty() {
		t.Fatal("hub not empty")
	}
}

func TestFanout(t *testing.T) {
	agents, chat := NewHub(), NewHub()
	agent, agentDone, _ := agents.subscribe("", 0)
	defer agentDone()
	var lookups int
	var lookupErr error
	fanout := Fanout{Agents: agents, Chat: chat, RefOf: func(context.Context, int64) (string, error) {
		lookups++
		return "chat:a", lookupErr
	}}
	payload := []byte(`{"type":"ticket.changed","ticketId":7}`)
	send := func() { fanout.ticketChanged(context.Background(), payload, slog.New(slog.DiscardHandler)) }

	send() // nobody is chatting, so there is nothing to look up
	if lookups != 0 || string(<-agent) != string(payload) {
		t.Fatalf("lookups=%d", lookups)
	}

	a, aDone, _ := chat.subscribe("chat:a", 5)
	defer aDone()
	b, bDone, _ := chat.subscribe("chat:b", 5)
	defer bDone()
	send()
	if got := string(<-a); got != `{"type":"changed"}` || len(b) != 0 {
		t.Fatalf("a got %s, b has %d", got, len(b))
	}

	lookupErr = errors.New("postgres down")
	send()
	if string(<-a) != string(resync) || string(<-b) != string(resync) {
		t.Fatal("chat clients must reload when the lookup fails")
	}
}
