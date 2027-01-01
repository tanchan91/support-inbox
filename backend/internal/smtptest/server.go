// Package smtptest is a fake SMTP server for tests, in the spirit of httptest.
package smtptest

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
)

// The points where a test can change the server's answer.
const (
	Greeting = "greeting"
	Auth     = "auth"
	From     = "mail"
	Rcpt     = "rcpt"
	Data     = "data"
	EndData  = "end"
)

// The answers that are not SMTP replies.
const (
	Drop = "drop" // close the connection without answering
	Hang = "hang" // never answer
)

// Mail is an email the server received in full.
type Mail struct {
	To string
	// Raw is the content exactly as it was on the wire, dot-stuffing included.
	Raw string
}

// Text is the content with dot-stuffing undone.
func (m Mail) Text() string {
	return strings.TrimPrefix(strings.ReplaceAll("\n"+m.Raw, "\n..", "\n."), "\n")
}

type Server struct {
	Addr string

	mu     sync.Mutex
	answer func(stage, to string) string
	mails  []Mail
	conns  []net.Conn
}

// New starts a server that accepts everything until Answer says otherwise.
func New(t testing.TB) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Addr: listener.Addr().String()}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, conn)
			s.mu.Unlock()
			wg.Go(func() { s.serve(conn) })
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		s.mu.Lock()
		for _, c := range s.conns {
			_ = c.Close()
		}
		s.mu.Unlock()
		wg.Wait()
	})
	return s
}

// Answer sets a function that picks the reply for a stage; "" means the normal reply.
func (s *Server) Answer(f func(stage, to string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = f
}

func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	to := ""
	// reply sends the answer for a stage; false means the connection is finished.
	reply := func(stage, normal string) (string, bool) {
		s.mu.Lock()
		answer := s.answer
		s.mu.Unlock()
		line := ""
		if answer != nil {
			line = answer(stage, to)
		}
		switch line {
		case "":
			line = normal
		case Drop:
			return "", false
		case Hang:
			// Wait until the client gives up or the test ends.
			for {
				if _, err := r.ReadByte(); err != nil {
					return "", false
				}
			}
		}
		_, err := conn.Write([]byte(line + "\r\n"))
		return line, err == nil
	}

	if _, ok := reply(Greeting, "220 test"); !ok {
		return
	}
	for {
		command, err := r.ReadString('\n')
		if err != nil {
			return
		}
		verb := strings.ToUpper(command)
		ok := true
		switch {
		case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"):
			_, err = conn.Write([]byte("250-test\r\n250 AUTH PLAIN\r\n"))
			ok = err == nil
		case strings.HasPrefix(verb, "AUTH"):
			_, ok = reply(Auth, "235 ok")
		case strings.HasPrefix(verb, "MAIL"):
			_, ok = reply(From, "250 ok")
		case strings.HasPrefix(verb, "RCPT"):
			_, rest, _ := strings.Cut(command, "<")
			to, _, _ = strings.Cut(rest, ">")
			_, ok = reply(Rcpt, "250 ok")
		case strings.HasPrefix(verb, "DATA"):
			var line string
			if line, ok = reply(Data, "354 go on"); ok && strings.HasPrefix(line, "354") {
				ok = s.receive(r, to, reply)
			}
		case strings.HasPrefix(verb, "QUIT"):
			_, _ = conn.Write([]byte("221 bye\r\n"))
			return
		default:
			_, err = conn.Write([]byte("502 unknown\r\n"))
			ok = err == nil
		}
		if !ok {
			return
		}
	}
}

func (s *Server) receive(r *bufio.Reader, to string, reply func(stage, normal string) (string, bool)) bool {
	var raw strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return false
		}
		if line == ".\r\n" {
			break
		}
		raw.WriteString(line)
	}
	mail := Mail{To: to, Raw: raw.String()}
	line, ok := reply(EndData, "250 queued")
	// A dropped connection still leaves the server with the email.
	if !ok || strings.HasPrefix(line, "2") {
		s.mu.Lock()
		s.mails = append(s.mails, mail)
		s.mu.Unlock()
	}
	return ok
}
