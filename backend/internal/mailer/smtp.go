package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"time"
)

// sessionTimeout covers the whole conversation with the server, from dialing to quitting.
const sessionTimeout = 20 * time.Second

type Config struct {
	Addr     string // host:port
	Username string // empty means no authentication
	Password string
	StartTLS bool
	From     mail.Address
}

type SMTP struct {
	config  Config
	timeout time.Duration
}

func New(config Config) *SMTP {
	return &SMTP{config: config, timeout: sessionTimeout}
}

// permanentError marks a failure that sending again cannot fix.
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// IsPermanent reports whether the email was refused for good. Everything else, including
// our own login or sender being refused, is worth another try.
func IsPermanent(err error) bool {
	return errors.As(err, new(permanentError))
}

// refused wraps the server's answer about the recipient or the content: a 5xx code
// there is final.
func refused(step string, err error) error {
	var reply *textproto.Error
	wrapped := fmt.Errorf("%s: %w", step, err)
	if errors.As(err, &reply) && reply.Code >= 500 {
		return permanentError{wrapped}
	}
	return wrapped
}

// Send returns nil once the server has accepted the email.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	data, err := Build(s.config.From, m, time.Now())
	if errors.Is(err, errInvalidRecipient) {
		return permanentError{err}
	}
	if err != nil {
		return fmt.Errorf("build email: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.config.Addr)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close()
	// net/smtp knows nothing about contexts; a deadline on the connection stops every
	// read and write when the time is up.
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}

	host, _, err := net.SplitHostPort(s.config.Addr)
	if err != nil {
		return fmt.Errorf("smtp address: %w", err)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("greeting: %w", err)
	}
	if s.config.StartTLS {
		if err := client.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if s.config.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.config.Username, s.config.Password, host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := client.Mail(s.config.From.Address); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	if err := client.Rcpt(m.To); err != nil {
		return refused("rcpt to", err)
	}
	w, err := client.Data()
	if err != nil {
		return refused("data", err)
	}
	// The writer doubles a leading dot, so a line with a single dot cannot end the email.
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	// Close reads the server's answer: this is where the email is accepted or refused.
	if err := w.Close(); err != nil {
		return refused("end of data", err)
	}
	// The email is accepted; an error while saying goodbye must not cause a second copy.
	_ = client.Quit()
	return nil
}
