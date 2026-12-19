package mail

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net"
	netmail "net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/config"
)

// fakeSMTP is a minimal SMTP server without TLS.
type fakeSMTP struct {
	t  *testing.T
	ln net.Listener

	mu       sync.Mutex
	failMail int // answer 451 to this many MAIL FROM commands
	auths    []string
	messages []string
	mailCmds int
	quits    int
	gotData  chan struct{}
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{t: t, ln: ln, gotData: make(chan struct{}, 16)}
	go f.serve()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(c)
	}
}

func (f *fakeSMTP) handle(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-fake")
			say("250 AUTH PLAIN")
		case strings.HasPrefix(cmd, "AUTH"):
			f.mu.Lock()
			f.auths = append(f.auths, line)
			f.mu.Unlock()
			say("235 ok")
		case strings.HasPrefix(cmd, "MAIL FROM"):
			f.mu.Lock()
			f.mailCmds++
			fail := f.failMail > 0
			if fail {
				f.failMail--
			}
			f.mu.Unlock()
			if fail {
				say("451 try later")
			} else {
				say("250 ok")
			}
		case strings.HasPrefix(cmd, "RCPT TO"):
			say("250 ok")
		case cmd == "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			f.mu.Lock()
			f.messages = append(f.messages, b.String())
			f.mu.Unlock()
			say("250 queued")
			f.gotData <- struct{}{}
		case cmd == "RSET" || cmd == "NOOP":
			say("250 ok")
		case cmd == "QUIT":
			f.mu.Lock()
			f.quits++
			f.mu.Unlock()
			say("221 bye")
			return
		default:
			say("502 unknown")
		}
	}
}

func (f *fakeSMTP) cfg() config.Mail {
	return config.Mail{
		Host: "127.0.0.1", Port: f.port(), User: "bot", Password: "secret",
		From: "bedocu <docs@example.com>", TLS: "none",
	}
}

func startSender(t *testing.T, cfg config.Mail, log *slog.Logger) *Sender {
	t.Helper()
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := New(cfg, log)
	s.Backoff = []time.Duration{time.Millisecond, time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	go s.Run(ctx)
	t.Cleanup(func() {
		cancel()
		_ = s.Close(context.Background())
	})
	return s
}

func waitData(t *testing.T, f *fakeSMTP) string {
	t.Helper()
	select {
	case <-f.gotData:
	case <-time.After(5 * time.Second):
		t.Fatal("no mail delivered")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.messages[len(f.messages)-1]
}

func TestDeliverMultipart(t *testing.T) {
	f := newFakeSMTP(t)
	s := startSender(t, f.cfg(), nil)
	if err := s.Send(Message{To: "Ana Šimić <ana@example.org>", Subject: "Prijava – kod", Text: "Kod: 123\nRed dva", HTML: "<p>Kod: <b>123</b></p>"}); err != nil {
		t.Fatal(err)
	}
	raw := waitData(t, f)
	if !strings.Contains(raw, "\r\n\r\n") || strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\n") {
		t.Fatalf("message must use CRLF line endings:\n%q", raw)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	subj, err := dec.DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != "Prijava – kod" {
		t.Fatalf("subject = %q, %v (raw %q)", subj, err, msg.Header.Get("Subject"))
	}
	if strings.ContainsRune(msg.Header.Get("Subject"), '–') {
		t.Fatalf("non-ASCII subject not encoded: %q", msg.Header.Get("Subject"))
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 1 || to[0].Address != "ana@example.org" || to[0].Name != "Ana Šimić" {
		t.Fatalf("to = %v, %v", to, err)
	}
	for _, h := range []string{"From", "Date", "Message-Id", "Mime-Version"} {
		if msg.Header.Get(h) == "" {
			t.Errorf("missing header %s", h)
		}
	}
	if id := msg.Header.Get("Message-Id"); !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("message-id = %q", id)
	}
	if _, err := msg.Header.Date(); err != nil {
		t.Errorf("date: %v", err)
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("content-type = %q, %v", mt, err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	want := []struct{ ctype, body string }{
		{"text/plain", "Kod: 123\r\nRed dva"},
		{"text/html", "<p>Kod: <b>123</b></p>"},
	}
	for _, w := range want {
		p, err := mr.NextPart() // decodes quoted-printable
		if err != nil {
			t.Fatal(err)
		}
		ct, ps, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if ct != w.ctype || ps["charset"] != "utf-8" {
			t.Errorf("part type = %q %v, want %s", ct, ps, w.ctype)
		}
		b, _ := io.ReadAll(p)
		if string(b) != w.body {
			t.Errorf("%s body = %q, want %q", w.ctype, b, w.body)
		}
	}
	if _, err := mr.NextPart(); !errors.Is(err, io.EOF) {
		t.Errorf("extra part: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.auths) != 1 || !strings.HasPrefix(f.auths[0], "AUTH PLAIN") {
		t.Errorf("auths = %v", f.auths)
	}
}

func TestDeliverPlainTextOnly(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := f.cfg()
	cfg.User, cfg.Password = "", ""
	s := startSender(t, cfg, nil)
	if err := s.Send(Message{To: "bob@example.org", Subject: "Hi", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(waitData(t, f)))
	if err != nil {
		t.Fatal(err)
	}
	if ct := msg.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.auths) != 0 {
		t.Errorf("AUTH without a user: %v", f.auths)
	}
}

func TestRetryAfterTransientFailure(t *testing.T) {
	f := newFakeSMTP(t)
	f.failMail = 1
	s := startSender(t, f.cfg(), nil)
	if err := s.Send(Message{To: "bob@example.org", Subject: "Hi", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	waitData(t, f)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mailCmds != 2 || len(f.messages) != 1 {
		t.Errorf("MAIL FROM %d times, %d messages; want 2, 1", f.mailCmds, len(f.messages))
	}
}

func TestSendValidation(t *testing.T) {
	s := New(config.Mail{Dev: true, From: "docs@example.com"}, nil)
	tests := []struct {
		name string
		m    Message
		want error
	}{
		{"ok", Message{To: "a@example.org", Subject: "s", Text: "t"}, nil},
		{"crlf in to", Message{To: "a@example.org\r\nBcc: x@evil.test", Subject: "s", Text: "t"}, ErrInvalid},
		{"lf in subject", Message{To: "a@example.org", Subject: "s\nBcc: x@evil.test", Text: "t"}, ErrInvalid},
		{"bad address", Message{To: "not an address", Subject: "s", Text: "t"}, ErrInvalid},
		{"empty body", Message{To: "a@example.org", Subject: "s"}, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := s.Send(tt.m); !errors.Is(err, tt.want) {
				t.Errorf("Send = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDisabled(t *testing.T) {
	s := New(config.Mail{Port: 587, TLS: "starttls"}, nil)
	if s.Enabled() {
		t.Fatal("enabled without host or dev")
	}
	if err := s.Send(Message{To: "a@example.org", Subject: "s", Text: "t"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("Send = %v, want ErrDisabled", err)
	}
	if err := s.Check(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("Check = %v, want ErrDisabled", err)
	}
}

func TestQueueFull(t *testing.T) {
	s := New(config.Mail{Dev: true, From: "docs@example.com"}, nil) // not running
	m := Message{To: "a@example.org", Subject: "s", Text: "t"}
	for range QueueSize {
		if err := s.Send(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Send(m); !errors.Is(err, ErrQueueFull) {
		t.Errorf("Send = %v, want ErrQueueFull", err)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

func TestDevModeLogs(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := f.cfg()
	cfg.Dev = true // dev wins over host
	var buf syncBuffer
	s := New(cfg, slog.New(slog.NewJSONHandler(&buf, nil)))
	go s.Run(context.Background())
	if err := s.Send(Message{To: "a@example.org", Subject: "Code", Text: "your code 424242"}); err != nil {
		t.Fatal(err)
	}
	// Close drains the queue before returning.
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"a@example.org", "Code", "your code 424242", "dev mode"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q: %s", want, out)
		}
	}
	if err := s.Check(context.Background()); err != nil {
		t.Errorf("Check in dev mode = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mailCmds != 0 {
		t.Error("dev mode talked to the SMTP server")
	}
	if err := s.Send(Message{To: "a@example.org", Subject: "s", Text: "t"}); err == nil {
		t.Error("Send after Close succeeded")
	}
}

func TestCloseDrainsQueue(t *testing.T) {
	f := newFakeSMTP(t)
	s := New(f.cfg(), slog.New(slog.DiscardHandler))
	for range 3 {
		if err := s.Send(Message{To: "a@example.org", Subject: "s", Text: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Run starts already cancelled: it only drains.
	s.Run(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.messages) != 3 {
		t.Errorf("delivered %d, want 3", len(f.messages))
	}
}

func TestCheck(t *testing.T) {
	f := newFakeSMTP(t)
	s := New(f.cfg(), slog.New(slog.DiscardHandler))
	if err := s.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if len(f.auths) != 1 || f.quits != 1 || f.mailCmds != 0 {
		t.Errorf("auths %v, quits %d, mail %d", f.auths, f.quits, f.mailCmds)
	}
	f.mu.Unlock()

	cfg := f.cfg()
	cfg.TLS = "starttls"
	if err := New(cfg, nil).Check(context.Background()); !errors.Is(err, ErrNoStartTLS) {
		t.Errorf("starttls without server support = %v, want ErrNoStartTLS", err)
	}

	cfg = f.cfg()
	f.ln.Close()
	if err := New(cfg, nil).Check(context.Background()); err == nil {
		t.Error("Check against a closed port succeeded")
	}
}

func TestTemplates(t *testing.T) {
	tests := []struct {
		name     string
		build    func() (Message, error)
		subject  string
		inText   []string
		inHTML   []string
		notInAny []string
	}{
		{
			name:    "login code",
			build:   func() (Message, error) { return LoginCode("a@example.org", "Docs <b>", "123456", 10*time.Minute) },
			subject: "Your Docs <b> sign-in code",
			inText:  []string{"123456", "10 minutes", "Docs <b>"},
			inHTML:  []string{"123456", "10 minutes", "Docs &lt;b&gt;"},
		},
		{
			name: "magic link",
			build: func() (Message, error) {
				return MagicLink("a@example.org", "bedocu", `https://docs.example.com/login?t=a&b="><script>x</script>`, 15*time.Minute)
			},
			subject:  "Sign in to bedocu",
			inText:   []string{"https://docs.example.com/login?t=a&b=", "15 minutes"},
			inHTML:   []string{`href="https://docs.example.com/login?t=a&amp;b=%22%3e%3cscript%3ex%3c/script%3e"`, "&lt;script&gt;"},
			notInAny: []string{"<script>x"},
		},
		{
			name:    "verify email",
			build:   func() (Message, error) { return VerifyEmail("a@example.org", "bedocu", "654321", 90*time.Second) },
			subject: "Verify your email for bedocu",
			inText:  []string{"654321", "2 minutes"},
			inHTML:  []string{"654321"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := tt.build()
			if err != nil {
				t.Fatal(err)
			}
			if m.Subject != tt.subject || m.To != "a@example.org" {
				t.Errorf("subject %q to %q", m.Subject, m.To)
			}
			for _, s := range tt.inText {
				if !strings.Contains(m.Text, s) {
					t.Errorf("text lacks %q:\n%s", s, m.Text)
				}
			}
			for _, s := range tt.inHTML {
				if !strings.Contains(m.HTML, s) {
					t.Errorf("html lacks %q:\n%s", s, m.HTML)
				}
			}
			for _, s := range tt.notInAny {
				if strings.Contains(m.HTML, s) {
					t.Errorf("html contains %q unescaped", s)
				}
			}
			if strings.Contains(m.HTML, "{{") || strings.Contains(m.Text, "{{") {
				t.Error("unrendered template")
			}
		})
	}
	if _, _, _, err := Render("nope", TemplateData{}); err == nil {
		t.Error("unknown kind rendered")
	}
	m, _ := LoginCode("a@example.org", "x\r\nBcc: y@evil.test", "1", time.Minute)
	if strings.ContainsAny(m.Subject, "\r\n") {
		t.Errorf("subject has a line break: %q", m.Subject)
	}
}

func TestLastFailure(t *testing.T) {
	f := newFakeSMTP(t)
	f.failMail = 3 // every attempt of the first message (1 + 2 retries)
	s := startSender(t, f.cfg(), nil)
	if s.LastFailure() != nil {
		t.Fatal("failure before any mail")
	}
	if err := s.Send(Message{To: "bob@example.org", Subject: "Hi", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.LastFailure() == nil {
		if time.Now().After(deadline) {
			t.Fatal("the failed delivery was not recorded")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fl := s.LastFailure(); !strings.Contains(fl.Err, "451") || fl.At.IsZero() {
		t.Fatalf("failure = %+v", fl)
	}
	// A delivery that works clears it.
	if err := s.Send(Message{To: "bob@example.org", Subject: "Again", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	waitData(t, f)
	deadline = time.Now().Add(5 * time.Second)
	for s.LastFailure() != nil {
		if time.Now().After(deadline) {
			t.Fatal("failure not cleared")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var nilSender *Sender
	if nilSender.LastFailure() != nil {
		t.Fatal("nil sender")
	}
}
