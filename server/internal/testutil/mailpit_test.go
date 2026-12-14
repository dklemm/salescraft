package testutil_test

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The shared Mailpit receives what is sent to it, and Messages finds it by recipient only.
func TestMailpitReceives(t *testing.T) {
	m := testutil.NewMailpit(t)
	u, err := url.Parse(m.SMTPURL)
	if err != nil {
		t.Fatal(err)
	}
	to := "mailpit-" + strings.ToLower(testutil.WorkspaceSlug()) + "@example.com"
	body := "From: sender@example.com\r\nTo: " + to + "\r\nSubject: hello\r\n\r\nthe body\r\n"
	if err := smtp.SendMail(u.Host, nil, "sender@example.com", []string{to}, []byte(body)); err != nil {
		t.Fatalf("send: %v", err)
	}
	mails := m.WaitFor(t, to, 1)
	if len(mails) != 1 || mails[0].Subject != "hello" || !strings.Contains(mails[0].Text, "the body") || mails[0].From != "sender@example.com" {
		t.Errorf("mails = %+v", mails)
	}
	if other := m.Messages(t, "x"+to); len(other) != 0 {
		t.Errorf("another address got %d messages", len(other))
	}
}

// The secure Mailpit offers STARTTLS with a certificate a client verifies against RootCAs, and takes
// mail only after AUTH with its credentials.
func TestSecureMailpitRequiresTLSAndAuth(t *testing.T) {
	m := testutil.NewSecureMailpit(t)
	to := "secure-" + strings.ToLower(testutil.WorkspaceSlug()) + "@example.com"
	send := func(auth bool, roots *x509.CertPool) error {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", m.Addr)
		if err != nil {
			return err
		}
		c, err := smtp.NewClient(conn, m.ServerName) // the name AUTH and the certificate are checked against
		if err != nil {
			return err
		}
		defer func() { _ = c.Close() }() // the test only cares about the send's result
		steps := []func() error{}
		if roots != nil {
			steps = append(steps, func() error {
				return c.StartTLS(&tls.Config{ServerName: m.ServerName, RootCAs: roots, MinVersion: tls.VersionTLS12})
			})
		}
		if auth {
			steps = append(steps, func() error { return c.Auth(smtp.PlainAuth("", m.User, m.Password, m.ServerName)) })
		}
		steps = append(steps,
			func() error { return c.Mail("sender@example.com") },
			func() error { return c.Rcpt(to) },
			func() error {
				w, dataErr := c.Data()
				if dataErr != nil {
					return dataErr
				}
				if _, writeErr := w.Write([]byte("To: " + to + "\r\nSubject: secure\r\n\r\nbody\r\n")); writeErr != nil {
					return writeErr
				}
				return w.Close()
			},
			c.Quit,
		)
		for _, step := range steps {
			if stepErr := step(); stepErr != nil {
				return stepErr
			}
		}
		return nil
	}
	if err := send(false, nil); err == nil {
		t.Error("sent without STARTTLS")
	}
	if err := send(false, m.RootCAs); err == nil {
		t.Error("sent without AUTH")
	}
	if err := send(true, x509.NewCertPool()); err == nil {
		t.Error("certificate verified against an unrelated CA")
	}
	if err := send(true, m.RootCAs); err != nil {
		t.Fatalf("send with TLS and AUTH: %v", err)
	}
	if mails := m.WaitFor(t, to, 1); mails[0].Subject != "secure" {
		t.Errorf("mails = %+v", mails)
	}
}
