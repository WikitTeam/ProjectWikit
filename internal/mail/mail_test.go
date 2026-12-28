package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"
)

func parsed(t *testing.T, raw []byte) *mail.Message {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("mail.ReadMessage() err = %v, want nil", err)
	}
	return msg
}

func TestMessageHeaders(t *testing.T) {
	from := &mail.Address{Name: "SCP 云国分部", Address: "noreply@example.com"}
	now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
	raw, err := message(from, []string{"a@example.org"}, "主题", "正文", now)
	if err != nil {
		t.Fatalf("message() err = %v, want nil", err)
	}
	msg := parsed(t, raw)

	if got, err := msg.Header.Date(); err != nil || !got.Equal(now) {
		t.Errorf("Date = %v, %v, want %v", got, err, now)
	}
	if id := msg.Header.Get("Message-ID"); !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("Message-ID = %q, want <...@example.com>", id)
	}
	got, err := msg.Header.AddressList("From")
	if err != nil || len(got) != 1 || got[0].Name != from.Name || got[0].Address != from.Address {
		t.Errorf("From = %v, %v, want %v", got, err, from)
	}
	if got := msg.Header.Get("To"); got != "a@example.org" {
		t.Errorf("To = %q, want %q", got, "a@example.org")
	}
	if got := msg.Header.Get("Auto-Submitted"); got != "auto-generated" {
		t.Errorf("Auto-Submitted = %q, want %q", got, "auto-generated")
	}
	if got := msg.Header.Get("Content-Transfer-Encoding"); got != "base64" {
		t.Errorf("Content-Transfer-Encoding = %q, want %q", got, "base64")
	}
}

func TestMessageMessageIDsDiffer(t *testing.T) {
	from := &mail.Address{Address: "noreply@example.com"}
	a, _ := message(from, []string{"a@example.org"}, "s", "b", time.Now())
	b, _ := message(from, []string{"a@example.org"}, "s", "b", time.Now())
	if x, y := parsed(t, a).Header.Get("Message-ID"), parsed(t, b).Header.Get("Message-ID"); x == y {
		t.Errorf("Message-ID = %q twice, want distinct", x)
	}
}

func TestMessageHidesRecipientsFromEachOther(t *testing.T) {
	raw, err := message(&mail.Address{Address: "noreply@example.com"}, []string{"a@example.org", "b@example.org"}, "s", "b", time.Now())
	if err != nil {
		t.Fatalf("message() err = %v, want nil", err)
	}
	if got := parsed(t, raw).Header.Get("To"); got != "undisclosed-recipients:;" {
		t.Errorf("To = %q, want %q", got, "undisclosed-recipients:;")
	}
	if strings.Contains(string(raw), "a@example.org") || strings.Contains(string(raw), "b@example.org") {
		t.Errorf("message() = %q, want no recipient address", raw)
	}
}

func TestMessageBody(t *testing.T) {
	body := "第一行\n" + strings.Repeat("长", 400) + "\r\n.\n最后"
	raw, err := message(&mail.Address{Address: "noreply@example.com"}, []string{"a@example.org"}, "s", body, time.Now())
	if err != nil {
		t.Fatalf("message() err = %v, want nil", err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 78 {
			t.Errorf("message() line length = %d, want <= 78: %q", len(line), line)
		}
	}
	encoded, err := io.ReadAll(parsed(t, raw).Body)
	if err != nil {
		t.Fatalf("read body err = %v, want nil", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(encoded), "\r\n", ""))
	if err != nil {
		t.Fatalf("base64 decode err = %v, want nil", err)
	}
	want := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
	if string(decoded) != want {
		t.Errorf("body = %q, want %q", decoded, want)
	}
}

func TestMessageFoldsLongSubject(t *testing.T) {
	subject := strings.Repeat("很长的主题", 20)
	raw, err := message(&mail.Address{Address: "noreply@example.com"}, []string{"a@example.org"}, subject, "b", time.Now())
	if err != nil {
		t.Fatalf("message() err = %v, want nil", err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 78 {
			t.Errorf("message() line length = %d, want <= 78: %q", len(line), line)
		}
	}
	got, err := new(mime.WordDecoder).DecodeHeader(parsed(t, raw).Header.Get("Subject"))
	if err != nil || got != subject {
		t.Errorf("Subject = %q, %v, want %q", got, err, subject)
	}
}

type fakeServer struct {
	commands []string
	data     string
}

func serveOnce(t *testing.T, f *fakeServer) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() err = %v, want nil", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		reply := func(s string) { io.WriteString(conn, s+"\r\n") }
		reply("220 fake")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			f.commands = append(f.commands, line)
			switch {
			case strings.HasPrefix(line, "EHLO"):
				reply("250 fake")
			case line == "DATA":
				reply("354 go")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				f.data = b.String()
				reply("250 ok")
			case line == "QUIT":
				reply("221 bye")
				return
			default:
				reply("250 ok")
			}
		}
	}()
	return ln.Addr().String()
}

func TestSendEnvelope(t *testing.T) {
	f := &fakeServer{}
	host, port, _ := net.SplitHostPort(serveOnce(t, f))
	s := New(Config{Host: host, Port: port, From: "SCP 云国分部 <noreply@example.com>"})
	if err := s.Send(context.Background(), []string{"a@example.org"}, "主题", "正文"); err != nil {
		t.Fatalf("Send() err = %v, want nil", err)
	}
	want := []string{"EHLO example.com"}
	if len(f.commands) < 1 || f.commands[0] != want[0] {
		t.Errorf("commands[0] = %v, want %q", f.commands, want[0])
	}
	if !slices.Contains(f.commands, "RCPT TO:<a@example.org>") {
		t.Errorf("commands = %v, want RCPT TO:<a@example.org>", f.commands)
	}
	mailFrom := ""
	for _, c := range f.commands {
		if strings.HasPrefix(c, "MAIL FROM:") {
			mailFrom = c
		}
	}
	if !strings.HasPrefix(mailFrom, "MAIL FROM:<noreply@example.com>") {
		t.Errorf("MAIL FROM = %q, want MAIL FROM:<noreply@example.com>", mailFrom)
	}
	if !strings.Contains(f.data, "Message-ID: <") {
		t.Errorf("data = %q, want a Message-ID header", f.data)
	}
}

func TestSendRefusesBadAddresses(t *testing.T) {
	tests := []struct {
		name string
		from string
		to   string
	}{
		{"bad from", "not an address", "a@example.org"},
		{"header injection in recipient", "noreply@example.com", "a@example.org\r\nBcc: x@example.org"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := New(Config{Host: "127.0.0.1", Port: "1", From: tt.from})
			if err := s.Send(context.Background(), []string{tt.to}, "s", "b"); err == nil {
				t.Errorf("Send(from=%q, to=%q) err = nil, want an error", tt.from, tt.to)
			}
		})
	}
}
