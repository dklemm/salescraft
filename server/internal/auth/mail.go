package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Message is an email: one recipient, a subject and a plain-text body.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer sends email. The messages carry secret links: implementations never log their bodies.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// sendTimeout bounds one SMTP conversation, from dialling to QUIT.
const sendTimeout = 30 * time.Second

// NewMailer is the SMTP mailer for smtpURL (smtp:// or smtps://, credentials in the user info, an
// optional ?from=<address> sender, otherwise defaultFrom). Without smtpURL it is the stdout mailer,
// and it warns once, through logger, that email is not configured (docs/SPEC.md §4.6).
func NewMailer(ctx context.Context, smtpURL, defaultFrom string, stdout io.Writer, logger *slog.Logger) (Mailer, error) {
	if smtpURL == "" {
		logger.WarnContext(ctx, "email is not configured (CRM_SMTP_URL is unset): emails are written to stdout instead of being sent")
		return &StdoutMailer{w: stdout}, nil
	}
	return NewSMTPMailer(smtpURL, defaultFrom)
}

// SMTPMailer sends email through an SMTP server.
type SMTPMailer struct {
	u        *url.URL
	addr     string
	implicit bool // smtps://: TLS from the first byte
	from     string
	rootCAs  *x509.CertPool // the CAs a server certificate is verified against; nil is the system's
}

// NewSMTPMailer is the mailer for an smtp:// or smtps:// URL. Over smtp:// it upgrades with STARTTLS
// when the server offers it; credentials are sent only over TLS (or to localhost).
func NewSMTPMailer(raw, defaultFrom string) (*SMTPMailer, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("auth: the SMTP URL is not a URL") // the parse error can quote the password
	}
	m := &SMTPMailer{u: u, from: defaultFrom}
	port := u.Port()
	switch strings.ToLower(u.Scheme) {
	case "smtp":
		if port == "" {
			port = "25"
		}
	case "smtps":
		m.implicit = true
		if port == "" {
			port = "465"
		}
	default:
		return nil, errors.New("auth: the SMTP URL must be smtp:// or smtps://")
	}
	if u.Hostname() == "" {
		return nil, errors.New("auth: the SMTP URL names no host")
	}
	m.addr = net.JoinHostPort(u.Hostname(), port)
	if f := u.Query().Get("from"); f != "" {
		m.from = f
	}
	a, err := mail.ParseAddress(m.from)
	if err != nil || strings.ContainsAny(m.from, "\r\n") {
		return nil, fmt.Errorf("auth: the sender %q is not an email address", m.from)
	}
	m.from = a.String()
	return m, nil
}

// From is the sender's address.
func (m *SMTPMailer) From() string { return m.from }

// Send delivers msg in one SMTP conversation, bounded by sendTimeout.
func (m *SMTPMailer) Send(ctx context.Context, msg Message) error {
	data, err := compose(m.from, msg, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	conn, err := m.dial(ctx)
	if err != nil {
		return fmt.Errorf("auth: smtp: connect to %s: %w", m.addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline) // a connection that refuses deadlines fails its writes instead
	}
	c, err := smtp.NewClient(conn, m.u.Hostname())
	if err != nil {
		_ = conn.Close() // the greeting failed; the error says why
		return fmt.Errorf("auth: smtp: greeting: %w", smtpError(err))
	}
	defer func() { _ = c.Close() }() // after QUIT this only releases the connection
	if err := m.converse(c, msg.To, data); err != nil {
		return fmt.Errorf("auth: smtp: %w", err)
	}
	return nil
}

func (m *SMTPMailer) dial(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{}
	if m.implicit {
		td := &tls.Dialer{NetDialer: d, Config: m.tlsConfig()}
		conn, err := td.DialContext(ctx, "tcp", m.addr)
		if err != nil {
			return nil, fmt.Errorf("dial tls: %w", err)
		}
		return conn, nil
	}
	conn, err := d.DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	return conn, nil
}

// tlsConfig is the TLS of a connection to the server: its certificate is verified for the URL's host.
func (m *SMTPMailer) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: m.u.Hostname(), MinVersion: tls.VersionTLS12, RootCAs: m.rootCAs}
}

func (m *SMTPMailer) converse(c *smtp.Client, to string, data []byte) error {
	if !m.implicit {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(m.tlsConfig()); err != nil {
				return fmt.Errorf("starttls: %w", smtpError(err))
			}
		}
	}
	if m.u.User != nil {
		password, _ := m.u.User.Password()
		// PlainAuth refuses to send the credentials over a connection without TLS, except to localhost.
		if err := c.Auth(smtp.PlainAuth("", m.u.User.Username(), password, m.u.Hostname())); err != nil {
			return fmt.Errorf("auth: %w", smtpError(err))
		}
	}
	from, _ := mail.ParseAddress(m.from) // checked in NewSMTPMailer
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("mail from: %w", smtpError(err))
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("rcpt to: %w", smtpError(err))
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("data: %w", smtpError(err))
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write the message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("end the message: %w", smtpError(err))
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("quit: %w", smtpError(err))
	}
	return nil
}

// smtpReplyError is a mail server's refusal: its status code only. The server's text is dropped
// because it usually quotes the addresses ("550 5.1.1 <jane@example.com>: Recipient address
// rejected"), and errors end up in logs, which carry no personal data (CLAUDE.md, E9).
type smtpReplyError struct {
	Code int
}

func (e *smtpReplyError) Error() string { return fmt.Sprintf("smtp reply %d", e.Code) }

// smtpError replaces a server reply in err by its status code; other errors pass unchanged.
func smtpError(err error) error {
	if reply, ok := errors.AsType[*textproto.Error](err); ok {
		return &smtpReplyError{Code: reply.Code}
	}
	return err
}

// errHeaderInjection is a recipient or subject that would add a header of its own.
var errHeaderInjection = errors.New("auth: a line break in an email header")

// compose renders msg as an RFC 5322 message: UTF-8 plain text, quoted-printable, the subject
// encoded per RFC 2047.
func compose(from string, msg Message, now time.Time) ([]byte, error) {
	if strings.ContainsAny(msg.To+msg.Subject+from, "\r\n") {
		return nil, errHeaderInjection
	}
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return nil, fmt.Errorf("auth: recipient: %w", err)
	}
	var b bytes.Buffer
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	header("From", from)
	header("To", to.String())
	header("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	header("Date", now.UTC().Format(time.RFC1123Z))
	header("Message-ID", "<"+rand.Text()+"@"+domainOf(from)+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	body := strings.ReplaceAll(strings.ReplaceAll(msg.Body, "\r\n", "\n"), "\n", "\r\n")
	if _, err := qp.Write([]byte(body)); err != nil {
		return nil, fmt.Errorf("auth: encode the body: %w", err)
	}
	if err := qp.Close(); err != nil {
		return nil, fmt.Errorf("auth: encode the body: %w", err)
	}
	return b.Bytes(), nil
}

// domainOf is the domain of an address ("CRM <no-reply@crm.example.com>" → crm.example.com).
func domainOf(addr string) string {
	a, err := mail.ParseAddress(addr)
	if err != nil {
		return "localhost"
	}
	_, domain, _ := strings.Cut(a.Address, "@")
	return domain
}

// StdoutMailer writes each email as plain text to stdout instead of sending it (CRM_SMTP_URL unset):
// for development and self-hosting without a mail server. It writes to the stream directly, never
// through the structured logger or OTLP, because the links in the emails are secrets.
type StdoutMailer struct {
	mu sync.Mutex
	w  io.Writer
}

// NewStdoutMailer writes emails to w.
func NewStdoutMailer(w io.Writer) *StdoutMailer { return &StdoutMailer{w: w} }

// Send writes the email.
func (m *StdoutMailer) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := fmt.Fprintf(m.w, "----- email (not sent: CRM_SMTP_URL is not set) -----\nTo: %s\nSubject: %s\n\n%s\n----- end of email -----\n",
		msg.To, msg.Subject, strings.TrimRight(msg.Body, "\n"))
	if err != nil {
		return fmt.Errorf("auth: write the email to stdout: %w", err)
	}
	return nil
}
