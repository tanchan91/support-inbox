// Package broker wraps amqp091-go, which does not reconnect on its own when the
// connection is lost.
package broker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const dialTimeout = 5 * time.Second

// Client holds one RabbitMQ connection and reconnects in the background.
type Client struct {
	url      string
	topology Topology
	logger   *slog.Logger
	cancel   context.CancelFunc
	stopped  chan struct{}

	mu        sync.Mutex
	conn      *amqp.Connection
	connected chan struct{} // closed when conn is not nil

	// publishers is a pool of channels for publishing; a nil element is opened on demand.
	publishers chan *publishChannel
}

// New returns immediately, even if RabbitMQ is not running yet. It only fails when the
// url is wrong.
func New(url string, topology Topology, logger *slog.Logger) (*Client, error) {
	if _, err := amqp.ParseURI(url); err != nil {
		return nil, fmt.Errorf("rabbitmq url: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		url:        url,
		topology:   topology,
		logger:     logger,
		cancel:     cancel,
		stopped:    make(chan struct{}),
		connected:  make(chan struct{}),
		publishers: make(chan *publishChannel, publishChannels),
	}
	for range publishChannels {
		c.publishers <- nil
	}
	go c.maintain(ctx)
	return c, nil
}

// Close closes the connection. Call it only after the consumer and all publish calls
// have finished.
func (c *Client) Close() {
	c.cancel()
	<-c.stopped
}

// Ready is used by readyz.
func (c *Client) Ready(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil || c.conn.IsClosed() {
		return errors.New("rabbitmq not connected")
	}
	return nil
}

// Channel waits for a connection (at most until the ctx deadline), then opens a new
// channel. A channel should not be shared between goroutines, so each task opens its own.
func (c *Client) Channel(ctx context.Context) (*amqp.Channel, error) {
	for {
		c.mu.Lock()
		conn, connected := c.conn, c.connected
		c.mu.Unlock()
		if conn != nil {
			return conn.Channel()
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for rabbitmq: %w", ctx.Err())
		case <-connected:
		}
	}
}

func (c *Client) maintain(ctx context.Context) {
	defer close(c.stopped)
	var retry backoff
	for ctx.Err() == nil {
		conn, err := c.dial()
		if err != nil {
			c.logger.Warn("connect rabbitmq", "error", err)
			retry.wait(ctx)
			continue
		}
		retry = backoff{}
		closed := conn.NotifyClose(make(chan *amqp.Error, 1))
		c.setConn(conn)
		c.logger.Info("rabbitmq connected")

		select {
		case <-ctx.Done():
			c.setConn(nil)
			_ = conn.Close()
		case err := <-closed:
			c.setConn(nil)
			c.logger.Warn("rabbitmq connection lost", "error", err)
		}
	}
}

// dial connects and declares the queues, so a publisher never sends to a queue that
// does not exist yet.
func (c *Client) dial() (*amqp.Connection, error) {
	conn, err := amqp.DialConfig(c.url, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial:      amqp.DefaultDial(dialTimeout),
	})
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err == nil {
		err = c.topology.declare(ch)
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = ch.Close()
	return conn, nil
}

func (c *Client) setConn(conn *amqp.Connection) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn = conn
	if conn != nil {
		close(c.connected)
	} else {
		c.connected = make(chan struct{})
	}
}

// backoff doubles the wait between attempts, so we do not hammer RabbitMQ while it is
// restarting.
type backoff struct{ delay time.Duration }

func (b *backoff) wait(ctx context.Context) {
	b.delay = min(max(2*b.delay, 500*time.Millisecond), 15*time.Second)
	select {
	case <-ctx.Done():
	case <-time.After(b.delay):
	}
}
