// Package mail sends transactional mail (sign-in codes, magic links,
// address verification) over SMTP.
//
// Send never blocks: messages go into a buffered queue that Run drains in
// the background, retrying transient failures. In dev mode (BEDOCU_MAIL_DEV)
// mails are logged instead of sent.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vukilis/bedocu/internal/config"
)

// Defaults.
const (
	QueueSize    = 256
	DialTimeout  = 10 * time.Second
	SendTimeout  = 30 * time.Second
	DrainTimeout = 15 * time.Second
)

// Errors returned by Send.
var (
	ErrDisabled     = errors.New("mail: not configured")
	ErrQueueFull    = errors.New("mail: queue full")
	ErrInvalid      = errors.New("mail: invalid message")
	ErrNoStartTLS   = errors.New("mail: server does not offer STARTTLS")
	errNotRunning   = errors.New("mail: sender stopped")
	defaultBackoffs = []time.Duration{time.Second, 4 * time.Second}
)

// Message is one mail. HTML is optional; without it the mail is plain text.
type Message struct {
	To, Subject, Text, HTML string
}

// Sender queues and delivers mail.
type Sender struct {
	cfg config.Mail
	log *slog.Logger

	// Backoff is the wait before each retry; len(Backoff)+1 attempts in all.
	Backoff []time.Duration
	// DrainTimeout bounds how long Run keeps delivering queued mail after
	// it was asked to stop.
	DrainTimeout time.Duration
	// Now is the clock for the Date header.
	Now func() time.Time

	queue   chan Message
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
	started atomic.Bool
	// failure is the last message that could not be delivered after every
	// retry; a later delivery clears it (admin dashboard warning).
	failure atomic.Pointer[Failure]
}

// Failure is a message that could not be delivered.
type Failure struct {
	At  time.Time
	Err string
}

// LastFailure is the last undelivered message's error, if no delivery has
// worked since (nil = none).
func (s *Sender) LastFailure() *Failure {
	if s == nil {
		return nil
	}
	return s.failure.Load()
}

// New creates a Sender. Start its worker with Run.
func New(cfg config.Mail, log *slog.Logger) *Sender {
	if log == nil {
		log = slog.Default()
	}
	return &Sender{
		cfg: cfg, log: log,
		Backoff:      defaultBackoffs,
		DrainTimeout: DrainTimeout,
		Now:          time.Now,
		queue:        make(chan Message, QueueSize),
		stop:         make(chan struct{}),
		done:         make(chan struct{}),
	}
}

// Enabled reports whether mail can be delivered (SMTP or dev mode).
func (s *Sender) Enabled() bool { return s != nil && s.cfg.Enabled() }

// Send validates m and queues it without blocking.
func (s *Sender) Send(m Message) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	if err := validate(m); err != nil {
		return err
	}
	select {
	case <-s.stop:
		return errNotRunning
	default:
	}
	select {
	case s.queue <- m:
		return nil
	default:
		return ErrQueueFull
	}
}

func validate(m Message) error {
	if strings.ContainsAny(m.To, "\r\n") || strings.ContainsAny(m.Subject, "\r\n") {
		return fmt.Errorf("%w: line break in a header", ErrInvalid)
	}
	if _, err := netmail.ParseAddress(m.To); err != nil {
		return fmt.Errorf("%w: recipient %q: %w", ErrInvalid, m.To, err)
	}
	if m.Text == "" && m.HTML == "" {
		return fmt.Errorf("%w: empty body", ErrInvalid)
	}
	return nil
}

// Run delivers queued mail until ctx is cancelled or Close is called, then
// delivers what is already queued (one attempt each, bounded by
// DrainTimeout) and returns. Call it once, in its own goroutine.
func (s *Sender) Run(ctx context.Context) {
	if !s.started.CompareAndSwap(false, true) {
		return
	}
	defer close(s.done)
	// Deliveries outlive a cancelled ctx (each is bounded by SendTimeout);
	// ctx only ends the loop and cuts retry waits short.
	dctx := context.WithoutCancel(ctx)
	for {
		select {
		case <-ctx.Done():
			s.drain()
			return
		case <-s.stop:
			s.drain()
			return
		default:
		}
		select {
		case m := <-s.queue:
			s.deliverRetry(ctx, dctx, m)
		case <-ctx.Done():
		case <-s.stop:
		}
	}
}

// Close stops Run after it has delivered what is queued and waits for it
// (without a running Run, it delivers the queue itself). Mail sent after
// Close is refused.
func (s *Sender) Close(ctx context.Context) error {
	s.once.Do(func() { close(s.stop) })
	if s.started.CompareAndSwap(false, true) {
		// Run never started (or not yet): deliver the queue here, and a
		// later Run returns at once.
		s.drain()
		close(s.done)
		return nil
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("mail: close: %w", ctx.Err())
	}
}

func (s *Sender) drain() {
	ctx, cancel := context.WithTimeout(context.Background(), s.DrainTimeout)
	defer cancel()
	for {
		select {
		case m := <-s.queue:
			if ctx.Err() != nil {
				s.log.Warn("mail: dropped on shutdown", "to", m.To, "subject", m.Subject)
				continue
			}
			if err := s.deliver(ctx, m); err != nil {
				s.log.Error("mail: delivery failed on shutdown", "to", m.To, "subject", m.Subject, "err", err)
			}
		default:
			return
		}
	}
}

// deliverRetry tries m up to len(Backoff)+1 times. When ctx ends or Close
// is called during a wait, it makes one last attempt at once.
func (s *Sender) deliverRetry(ctx, dctx context.Context, m Message) {
	stopping := false
	for attempt := 0; ; attempt++ {
		err := s.deliver(dctx, m)
		if err == nil {
			s.failure.Store(nil)
			return
		}
		if stopping || attempt >= len(s.Backoff) || permanent(err) {
			s.log.Error("mail: delivery failed", "to", m.To, "subject", m.Subject, "attempts", attempt+1, "err", err)
			s.failure.Store(&Failure{At: s.Now(), Err: err.Error()})
			return
		}
		s.log.Warn("mail: delivery failed, retrying", "to", m.To, "attempt", attempt+1, "err", err)
		t := time.NewTimer(s.Backoff[attempt])
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			stopping = true
		case <-s.stop:
			t.Stop()
			stopping = true
		}
	}
}

// permanent reports a 5xx SMTP reply: retrying won't help.
func permanent(err error) bool {
	var te *textproto.Error
	return errors.As(err, &te) && te.Code >= 500
}

// deliver sends m once (or logs it in dev mode).
func (s *Sender) deliver(ctx context.Context, m Message) error {
	if s.cfg.Dev {
		s.log.Info("mail (dev mode, not sent)", "to", m.To, "subject", m.Subject, "text", m.Text)
		return nil
	}
	body, err := s.compose(m)
	if err != nil {
		return err
	}
	to, err := netmail.ParseAddress(m.To)
	if err != nil {
		return fmt.Errorf("mail: recipient: %w", err)
	}
	from, err := netmail.ParseAddress(s.cfg.From)
	if err != nil {
		return fmt.Errorf("mail: sender address: %w", err)
	}
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to.Address); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("mail: write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: end DATA: %w", err)
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("mail: QUIT: %w", err)
	}
	return nil
}

// Check connects to the SMTP server, negotiates TLS and authenticates as
// configured, then quits without sending. Nil in dev mode.
func (s *Sender) Check(ctx context.Context) error {
	if s.cfg.Dev {
		return nil
	}
	if !s.Enabled() {
		return ErrDisabled
	}
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Quit(); err != nil {
		return fmt.Errorf("mail: QUIT: %w", err)
	}
	return nil
}

// SendNow validates m and delivers it at once, one attempt, bounded by
// SendTimeout (dev mode logs it). For the admin's test mail, whose result
// the admin waits for; everything else goes through Send.
func (s *Sender) SendNow(ctx context.Context, m Message) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	if err := validate(m); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	return s.deliver(ctx, m)
}

// connect dials, says EHLO, sets up TLS and authenticates. The connection
// gets a deadline of SendTimeout for the whole exchange.
func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	tlsCfg := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}
	dctx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()
	var (
		conn net.Conn
		err  error
	)
	if s.cfg.TLS == "tls" {
		d := &tls.Dialer{Config: tlsCfg}
		conn, err = d.DialContext(dctx, "tcp", addr)
	} else {
		var d net.Dialer
		conn, err = d.DialContext(dctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("mail: connect %s: %w", addr, err)
	}
	deadline := time.Now().Add(SendTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("mail: greeting from %s: %w", addr, err)
	}
	fail := func(e error) (*smtp.Client, error) {
		c.Close()
		return nil, e
	}
	if err := c.Hello("localhost"); err != nil {
		return fail(fmt.Errorf("mail: EHLO: %w", err))
	}
	if s.cfg.TLS == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fail(ErrNoStartTLS)
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return fail(fmt.Errorf("mail: STARTTLS: %w", err))
		}
	}
	if s.cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.User, s.cfg.Password, s.cfg.Host)); err != nil {
			return fail(fmt.Errorf("mail: AUTH: %w", err))
		}
	}
	return c, nil
}

// compose builds the RFC 5322 message with CRLF line endings.
func (s *Sender) compose(m Message) ([]byte, error) {
	if err := validate(m); err != nil {
		return nil, err
	}
	to, _ := netmail.ParseAddress(m.To)
	from, err := netmail.ParseAddress(s.cfg.From)
	if err != nil {
		return nil, fmt.Errorf("mail: sender address: %w", err)
	}
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", from.String())
	h("To", to.String())
	h("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	h("Date", s.Now().Format(time.RFC1123Z))
	h("Message-ID", messageID(from.Address))
	h("MIME-Version", "1.0")

	if m.HTML == "" {
		h("Content-Type", "text/plain; charset=utf-8")
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQP(&b, m.Text); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}

	var parts bytes.Buffer
	mw := multipart.NewWriter(&parts)
	h("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	b.WriteString("\r\n")
	for _, p := range []struct{ ctype, body string }{
		{"text/plain; charset=utf-8", m.Text},
		{"text/html; charset=utf-8", m.HTML},
	} {
		if p.body == "" {
			continue
		}
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.ctype},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, fmt.Errorf("mail: mime part: %w", err)
		}
		if err := writeQP(pw, p.body); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("mail: mime: %w", err)
	}
	b.Write(parts.Bytes())
	return b.Bytes(), nil
}

func writeQP(w io.Writer, s string) error {
	// quotedprintable (Binary false) turns every line break into CRLF.
	q := quotedprintable.NewWriter(w)
	if _, err := q.Write([]byte(strings.ReplaceAll(s, "\r\n", "\n"))); err != nil {
		return fmt.Errorf("mail: encode body: %w", err)
	}
	if err := q.Close(); err != nil {
		return fmt.Errorf("mail: encode body: %w", err)
	}
	return nil
}

func messageID(from string) string {
	domain := "localhost"
	if i := strings.LastIndexByte(from, '@'); i >= 0 && i < len(from)-1 {
		domain = from[i+1:]
	}
	var r [16]byte
	_, _ = rand.Read(r[:])
	return "<" + hex.EncodeToString(r[:]) + "@" + domain + ">"
}
