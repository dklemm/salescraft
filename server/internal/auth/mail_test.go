package auth

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/testutil"
)

// An email is UTF-8 plain text, quoted-printable, with an RFC 2047 subject; its body and subject come
// back exactly as given, whatever they hold.
func TestComposeRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		subject := rapid.StringMatching(`[^\r\n]{0,80}`).Draw(t, "subject")
		body := strings.ReplaceAll(rapid.String().Draw(t, "body"), "\r", "")
		data, err := compose("CRM <no-reply@crm.test>", Message{To: "ivy@example.com", Subject: subject, Body: body}, time.Unix(0, 0))
		if err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("not a message: %v\n%s", err, data)
		}
		gotSubject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		if err != nil || gotSubject != strings.TrimSpace(subject) && gotSubject != subject {
			t.Fatalf("subject %q, want %q (%v)", gotSubject, subject, err)
		}
		raw, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.ReplaceAll(string(raw), "\r\n", "\n"); got != body {
			t.Fatalf("body %q, want %q", got, body)
		}
		if msg.Header.Get("To") != "<ivy@example.com>" || msg.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
			!strings.HasSuffix(msg.Header.Get("Message-ID"), "@crm.test>") {
			t.Fatalf("headers %v", msg.Header)
		}
	})
}

// A recipient or subject with a line break would add headers of its own: refused.
func TestComposeRefusesHeaderInjection(t *testing.T) {
	for _, m := range []Message{
		{To: "ivy@example.com\r\nBcc: eve@example.com", Subject: "x"},
		{To: "ivy@example.com", Subject: "x\nBcc: eve@example.com"},
	} {
		if _, err := compose("no-reply@crm.test", m, time.Now()); !errors.Is(err, errHeaderInjection) {
			t.Errorf("%+v: %v", m, err)
		}
	}
	if _, err := compose("no-reply@crm.test", Message{To: "not an address"}, time.Now()); err == nil {
		t.Error("a malformed recipient was accepted")
	}
}

func TestNewSMTPMailer(t *testing.T) {
	for _, tt := range []struct {
		url, from, addr, wantFrom string
		implicit                  bool
	}{
		{"smtp://mail.example.com", "no-reply@crm.test", "mail.example.com:25", "<no-reply@crm.test>", false},
		{"smtps://u:p@mail.example.com", "no-reply@crm.test", "mail.example.com:465", "<no-reply@crm.test>", true},
		{"smtp://mail.example.com:587?from=CRM%20%3Ccrm%40example.com%3E", "no-reply@crm.test", "mail.example.com:587", `"CRM" <crm@example.com>`, false},
	} {
		m, err := NewSMTPMailer(tt.url, tt.from)
		if err != nil {
			t.Errorf("%s: %v", tt.url, err)
			continue
		}
		if m.addr != tt.addr || m.From() != tt.wantFrom || m.implicit != tt.implicit {
			t.Errorf("%s: addr %s, from %s, implicit %v", tt.url, m.addr, m.From(), m.implicit)
		}
	}
	for _, bad := range []string{"http://mail.example.com", "smtp://", "smtp://mail.example.com?from=nobody", "::", "smtp://mail.example.com?from=a%0d%0aBcc:%20b@c.d"} {
		if _, err := NewSMTPMailer(bad, "no-reply@crm.test"); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// The password never appears in an error.
	if _, err := NewSMTPMailer("smtp://u:secret-pw@[::1", "x@y.z"); err == nil || strings.Contains(err.Error(), "secret-pw") {
		t.Errorf("error %v", err)
	}
}

// A mail server that is not there is an error naming the address, never a hang.
func TestSMTPMailerUnreachable(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens there now
	m, err := NewSMTPMailer("smtp://"+addr, "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	err = m.Send(context.Background(), Message{To: "ivy@example.com", Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), addr) {
		t.Errorf("Send = %v", err)
	}
	m.implicit = true
	if err := m.Send(context.Background(), Message{To: "ivy@example.com"}); err == nil {
		t.Error("Send over TLS to nothing succeeded")
	}
	if err := m.Send(context.Background(), Message{To: "bad\naddress"}); !errors.Is(err, errHeaderInjection) {
		t.Errorf("Send with a bad recipient = %v", err)
	}
}

// A server that greets and then refuses the recipient: the refusal is the error.
func TestSMTPMailerRefused(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 512)
		reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		reply("220 test")
		for _, answer := range []string{"250 hello", "250 ok", "550 no such user"} {
			if _, rerr := conn.Read(buf); rerr != nil {
				return
			}
			reply(answer)
		}
		_, _ = conn.Read(buf)
	}()
	m, err := NewSMTPMailer("smtp://"+ln.Addr().String(), "no-reply@crm.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(t.Context(), Message{To: "ivy@example.com", Subject: "s", Body: "b"}); err == nil || !strings.Contains(err.Error(), "550") {
		t.Errorf("Send = %v", err)
	}
}

func TestStdoutMailer(t *testing.T) {
	var out bytes.Buffer
	m := NewStdoutMailer(&out)
	if err := m.Send(t.Context(), Message{To: "ivy@example.com", Subject: "Hello", Body: "Line 1\nhttps://acme.crm.test/x#token=T\n"}); err != nil {
		t.Fatal(err)
	}
	want := "----- email (not sent: CRM_SMTP_URL is not set) -----\nTo: ivy@example.com\nSubject: Hello\n\nLine 1\nhttps://acme.crm.test/x#token=T\n----- end of email -----\n"
	if out.String() != want {
		t.Errorf("stdout %q", out.String())
	}
	if err := NewStdoutMailer(failingWriter{}).Send(t.Context(), Message{}); err == nil {
		t.Error("a failed write was not reported")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// The limiter refuses a key at its maximum until the window that started with its first event ends;
// keys are counted apart.
func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(Limit{Max: 3, Window: time.Minute}, func() time.Time { return now })
	for i := range 3 {
		if !l.take("a") {
			t.Fatalf("take %d refused", i)
		}
	}
	if l.take("a") {
		t.Fatal("a fourth event allowed")
	}
	if !l.take("b") {
		t.Fatal("another key refused")
	}
	// An event given back frees its place in the window.
	l.giveBack("a")
	if !l.take("a") {
		t.Fatal("refused after giving one back")
	}
	if l.take("a") {
		t.Fatal("a refused take was counted as given back")
	}
	now = now.Add(59 * time.Second)
	if l.take("a") {
		t.Fatal("allowed before the window ended")
	}
	now = now.Add(time.Second)
	if !l.take("a") {
		t.Fatal("refused after the window")
	}
	// Giving back with no live window counts nothing.
	l.giveBack("z")
	if _, ok := l.counts["z"]; ok {
		t.Error("giving back created a window")
	}
	// Ended windows are pruned.
	now = now.Add(2 * time.Minute)
	l.take("c")
	if _, ok := l.counts["a"]; ok {
		t.Error("an ended window was kept")
	}
}

// Production relays upgrade with STARTTLS and require AUTH over TLS. Against a Mailpit that does both:
// the mailer upgrades before it authenticates, verifies the server's certificate for the URL's host,
// sends the credentials of the URL and the message arrives. Wrong credentials are an error carrying
// the reply code and not the password; an untrusted certificate is an error before any credentials.
func TestSMTPMailerSTARTTLSAndAuth(t *testing.T) {
	mp := testutil.NewSecureMailpit(t)
	mailer := func(user, password string, roots *x509.CertPool) *SMTPMailer {
		t.Helper()
		_, port, err := net.SplitHostPort(mp.Addr)
		if err != nil {
			t.Fatal(err)
		}
		u := url.URL{Scheme: "smtp", User: url.UserPassword(user, password), Host: net.JoinHostPort(mp.ServerName, port)}
		m, err := NewSMTPMailer(u.String(), "no-reply@crm.test")
		if err != nil {
			t.Fatal(err)
		}
		m.addr, m.rootCAs = mp.Addr, roots // the certificate's name does not resolve; dial the container
		return m
	}
	to := "tls-" + strings.ToLower(testutil.WorkspaceSlug()) + "@example.com"
	if err := mailer(mp.User, mp.Password, mp.RootCAs).Send(t.Context(), Message{To: to, Subject: "over TLS", Body: "the body"}); err != nil {
		t.Fatalf("Send over STARTTLS with AUTH: %v", err)
	}
	if mails := mp.WaitFor(t, to, 1); mails[0].Subject != "over TLS" || !strings.Contains(mails[0].Text, "the body") {
		t.Errorf("received %+v", mails[0])
	}

	wrong := "wrong-" + mp.Password
	err := mailer(mp.User, wrong, mp.RootCAs).Send(t.Context(), Message{To: to, Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "auth: smtp reply 535") || strings.Contains(err.Error(), wrong) {
		t.Errorf("Send with wrong credentials = %v, want the 535 reply without the password", err)
	}
	err = mailer(mp.User, mp.Password, nil).Send(t.Context(), Message{To: to, Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "starttls") {
		t.Errorf("Send to a server with an untrusted certificate = %v, want a STARTTLS error", err)
	}
	if n := len(mp.Messages(t, to)); n != 1 {
		t.Errorf("%d messages arrived, want only the authenticated one", n)
	}
}

// Whatever a name brings into a subject, headerText makes it one header line compose accepts: every
// control character becomes a space and every other character is kept, in place.
func TestHeaderTextIsOneLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "subject")
		got := headerText(s)
		if _, err := compose("from@example.com", Message{To: "to@example.com", Subject: got}, time.Now()); err != nil {
			t.Fatalf("compose(%q): %v", got, err)
		}
		in, out := []rune(s), []rune(got)
		if len(in) != len(out) {
			t.Fatalf("%q became %q", s, got)
		}
		for i, r := range in {
			want := r
			if unicode.IsControl(r) {
				want = ' '
			}
			if out[i] != want {
				t.Fatalf("%q became %q at %d", s, got, i)
			}
		}
	})
}
