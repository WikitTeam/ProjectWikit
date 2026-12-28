// Package mail delivers the few messages the site sends by itself.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

const dialTimeout = 10 * time.Second

var ErrNoSender = errors.New("mail: no from address is configured")

type Sender interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

type Config struct {
	Host     string
	Port     string
	Username string
	Password string
	UseTLS   bool
	Implicit bool
	From     string
}

type Console struct {
	Log *slog.Logger
}

var _ Sender = (*Console)(nil)

func (c *Console) Send(_ context.Context, to []string, subject, body string) error {
	log := c.Log
	if log == nil {
		log = slog.Default()
	}
	log.Info("mail not sent, no mail host configured", "to", strings.Join(to, ", "), "subject", subject, "body", body)
	return nil
}

type SMTP struct {
	Config
}

var _ Sender = (*SMTP)(nil)

func New(c Config) Sender {
	if c.Host == "" {
		return &Console{}
	}
	return &SMTP{Config: c}
}

func (s *SMTP) Send(ctx context.Context, to []string, subject, body string) error {
	if s.From == "" {
		return ErrNoSender
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return fmt.Errorf("parse from %q: %w", s.From, err)
	}
	recipients := make([]string, 0, len(to))
	for _, one := range to {
		parsed, err := mail.ParseAddress(one)
		if err != nil {
			return fmt.Errorf("parse recipient %q: %w", one, err)
		}
		recipients = append(recipients, parsed.Address)
	}
	msg, err := message(from, recipients, subject, body, time.Now())
	if err != nil {
		return err
	}

	address := net.JoinHostPort(s.Host, s.Port)
	conn, err := s.dial(ctx, address)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("open mail session with %s: %w", address, err)
	}
	defer client.Close()

	if err := client.Hello(domainOf(from.Address)); err != nil {
		return fmt.Errorf("greet %s: %w", address, err)
	}
	if s.UseTLS && !s.Implicit {
		if err := client.StartTLS(&tls.Config{ServerName: s.Host}); err != nil {
			return fmt.Errorf("start TLS with %s: %w", address, err)
		}
	}
	if s.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return fmt.Errorf("authenticate with %s: %w", address, err)
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return fmt.Errorf("send from %s: %w", from.Address, err)
	}
	for _, one := range recipients {
		if err := client.Rcpt(one); err != nil {
			return fmt.Errorf("send to %s: %w", one, err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if _, err := writer.Write(msg); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	return client.Quit()
}

func (s *SMTP) dial(ctx context.Context, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: dialTimeout}
	if s.Implicit {
		conn, err := (&tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: s.Host}}).
			DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, fmt.Errorf("dial mail host %s over TLS: %w", address, err)
		}
		return conn, nil
	}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("dial mail host %s: %w", address, err)
	}
	return conn, nil
}

func message(from *mail.Address, to []string, subject, body string, now time.Time) ([]byte, error) {
	id, err := messageID(domainOf(from.Address))
	if err != nil {
		return nil, err
	}
	// Several recipients are usually one person's old and new address, or
	// strangers to each other, and neither should learn the other's address.
	recipient := "undisclosed-recipients:;"
	if len(to) == 1 {
		recipient = to[0]
	}

	var b strings.Builder
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: " + id + "\r\n")
	b.WriteString("From: " + from.String() + "\r\n")
	b.WriteString("To: " + recipient + "\r\n")
	b.WriteString("Subject:" + foldSubject(subject) + "\r\n")
	b.WriteString("Auto-Submitted: auto-generated\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n")
	b.WriteString("\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return []byte(b.String()), nil
}

func foldSubject(subject string) string {
	encoded := mime.QEncoding.Encode("utf-8", subject)
	if !strings.HasPrefix(encoded, "=?") {
		return " " + encoded
	}
	return "\r\n " + strings.ReplaceAll(encoded, "?= =?", "?=\r\n =?")
}

func messageID(domain string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("make message id: %w", err)
	}
	return "<" + hex.EncodeToString(raw[:]) + "@" + domain + ">", nil
}

func domainOf(address string) string {
	_, domain, _ := strings.Cut(address, "@")
	return domain
}
