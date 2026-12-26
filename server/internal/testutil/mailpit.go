package testutil

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// MailpitImage is the test mail server (MIT licence): an SMTP server that keeps what it receives and
// shows it over an HTTP API. Pinned by digest.
const MailpitImage = "axllent/mailpit:v1.35.1@sha256:1f1a10999bb1ff72519f4d2693b1e08d878dd90f3beeb6abb5ecf1889f960721"

// Mailpit is the test run's mail server. Tests share it, so each sends to addresses of its own and
// reads only those.
type Mailpit struct {
	// SMTPURL is the smtp:// URL to send through (no TLS, no credentials).
	SMTPURL string
	api     string // http://host:port of the HTTP API
}

var sharedMailpit struct {
	once sync.Once
	m    *Mailpit
	err  error
}

// NewMailpit returns the test run's Mailpit, starting it on first use (reused by name like the
// Postgres container).
func NewMailpit(tb testing.TB) *Mailpit {
	tb.Helper()
	sharedMailpit.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		sharedMailpit.m, sharedMailpit.err = startMailpit(ctx)
	})
	if sharedMailpit.err != nil {
		tb.Fatalf("test Mailpit: %v", sharedMailpit.err)
	}
	return sharedMailpit.m
}

func startMailpit(ctx context.Context) (*Mailpit, error) {
	if err := pinReaper(ctx, os.Getenv, testcontainers.ReadConfig().Config.HubImageNamePrefix); err != nil {
		return nil, err
	}
	ctr, err := runContainer(ctx, func(ctx context.Context) (*testcontainers.DockerContainer, error) {
		return testcontainers.Run(ctx, MailpitImage,
			testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("accessible via http")),
			testcontainers.WithReuseByName(reuseName("mailpit", MailpitImage, os.Getenv)),
		)
	}, nil) // shared by name: never removed between attempts
	if err != nil {
		return nil, fmt.Errorf("start container: %w", err)
	}
	smtpAddr, err := reachableAddr(ctx, ctr, "1025/tcp")
	if err != nil {
		return nil, err
	}
	apiAddr, err := reachableAddr(ctx, ctr, "8025/tcp")
	if err != nil {
		return nil, err
	}
	return &Mailpit{SMTPURL: "smtp://" + smtpAddr, api: "http://" + apiAddr}, nil
}

// reuseName names a shared container: per test run with Ryuk (which removes it), one per image where
// Ryuk is disabled (see containerName).
func reuseName(kind, image string, getenv func(string) string) string {
	if ryukDisabled(getenv) {
		digest := image[strings.LastIndex(image, ":")+1:]
		return "crm-test-" + kind + "-" + digest[:12]
	}
	return "crm-test-" + kind + "-" + testcontainers.SessionID()
}

// Mail is a message Mailpit received.
type Mail struct {
	ID      string
	From    string
	To      []string
	Subject string
	Text    string
}

// Messages returns the messages to the address, newest first.
func (m *Mailpit) Messages(tb testing.TB, to string) []Mail {
	tb.Helper()
	var list struct {
		Messages []struct {
			ID string `json:"ID"`
		} `json:"messages"`
	}
	m.get(tb, "/api/v1/search?query="+url.QueryEscape(`to:"`+to+`"`), &list)
	mails := make([]Mail, 0, len(list.Messages))
	for _, msg := range list.Messages {
		var full struct {
			From struct {
				Address string `json:"Address"`
			} `json:"From"`
			To []struct {
				Address string `json:"Address"`
			} `json:"To"`
			Subject string `json:"Subject"`
			Text    string `json:"Text"`
		}
		m.get(tb, "/api/v1/message/"+url.PathEscape(msg.ID), &full)
		mail := Mail{ID: msg.ID, From: full.From.Address, Subject: full.Subject, Text: full.Text}
		for _, a := range full.To {
			mail.To = append(mail.To, a.Address)
		}
		// The search matches the address anywhere in the To header; keep exact matches only.
		for _, a := range mail.To {
			if strings.EqualFold(a, to) {
				mails = append(mails, mail)
				break
			}
		}
	}
	return mails
}

// WaitFor waits up to 10 s for n messages to the address and returns them, newest first.
func (m *Mailpit) WaitFor(tb testing.TB, to string, n int) []Mail {
	tb.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		mails := m.Messages(tb, to)
		if len(mails) >= n {
			return mails
		}
		if time.Now().After(deadline) {
			tb.Fatalf("%d messages to %s after 10 s, want %d", len(mails), to, n)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (m *Mailpit) get(tb testing.TB, path string, into any) {
	tb.Helper()
	req, err := http.NewRequestWithContext(tb.Context(), http.MethodGet, m.api+path, http.NoBody)
	if err != nil {
		tb.Fatalf("mailpit: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		tb.Fatalf("mailpit: %v", err)
	}
	defer func() { _ = resp.Body.Close() }() // a read body leaves nothing to close-check
	if resp.StatusCode != http.StatusOK {
		tb.Fatalf("mailpit %s: %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		tb.Fatalf("mailpit %s: %v", path, err)
	}
}

// SecureMailpit is a Mailpit of the test's own, as production relays are: it offers STARTTLS with a
// certificate for ServerName signed by RootCAs, and accepts mail only after AUTH with User and
// Password over TLS.
type SecureMailpit struct {
	*Mailpit
	// Addr is the host:port to dial; ServerName is the name its certificate is for, which a client
	// verifies against (it does not resolve, so the client dials Addr).
	Addr       string
	ServerName string
	RootCAs    *x509.CertPool
	User       string
	Password   string
}

// NewSecureMailpit starts a Mailpit with STARTTLS and SMTP AUTH for the test; it is removed when the
// test ends.
func NewSecureMailpit(tb testing.TB) *SecureMailpit {
	tb.Helper()
	const serverName = "mail.crm.test"
	certPEM, keyPEM, _, roots, err := testCertificate(serverName, 24*time.Hour)
	if err != nil {
		tb.Fatalf("secure Mailpit: %v", err)
	}
	ctx, cancel := context.WithTimeout(tb.Context(), 3*time.Minute)
	defer cancel()
	if err = pinReaper(ctx, os.Getenv, testcontainers.ReadConfig().Config.HubImageNamePrefix); err != nil {
		tb.Fatalf("secure Mailpit: %v", err)
	}
	s := &SecureMailpit{ServerName: serverName, RootCAs: roots, User: "crm", Password: "pw-" + rand.Text()}
	ctr, err := runContainer(ctx, func(ctx context.Context) (*testcontainers.DockerContainer, error) {
		return testcontainers.Run(ctx, MailpitImage,
			testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
			testcontainers.WithFiles(
				testcontainers.ContainerFile{Reader: bytes.NewReader(certPEM), ContainerFilePath: "/certs/cert.pem", FileMode: 0o644},
				testcontainers.ContainerFile{Reader: bytes.NewReader(keyPEM), ContainerFilePath: "/certs/key.pem", FileMode: 0o644},
			),
			testcontainers.WithEnv(map[string]string{
				"MP_SMTP_TLS_CERT":         "/certs/cert.pem",
				"MP_SMTP_TLS_KEY":          "/certs/key.pem",
				"MP_SMTP_REQUIRE_STARTTLS": "true",
				"MP_SMTP_AUTH":             s.User + ":" + s.Password,
			}),
			testcontainers.WithWaitStrategy(wait.ForLog("accessible via http")),
		)
	}, terminate[*testcontainers.DockerContainer])
	testcontainers.CleanupContainer(tb, ctr)
	if err != nil {
		tb.Fatalf("secure Mailpit: start container: %v", err)
	}
	if s.Addr, err = reachableAddr(ctx, ctr, "1025/tcp"); err != nil {
		tb.Fatalf("secure Mailpit: %v", err)
	}
	apiAddr, err := reachableAddr(ctx, ctr, "8025/tcp")
	if err != nil {
		tb.Fatalf("secure Mailpit: %v", err)
	}
	s.Mailpit = &Mailpit{SMTPURL: "smtp://" + s.Addr, api: "http://" + apiAddr}
	return s
}

// testCertificate is a server certificate (PEM) for the name, valid for the duration, with its key,
// and the one-off CA that signed it (PEM, and as a pool).
func testCertificate(name string, valid time.Duration) (certPEM, keyPEM, caPEM []byte, roots *x509.CertPool, err error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("CA key: %w", err)
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "crm test CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(valid),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("CA certificate: %w", err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("CA certificate: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("server key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(valid),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("server certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("server key: %w", err)
	}
	roots = x509.NewCertPool()
	roots.AddCert(ca)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), roots, nil
}
