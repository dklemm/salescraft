package testutil

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// KeycloakImage is the test OpenID Connect provider (Apache 2.0 licence), pinned by digest.
const KeycloakImage = "quay.io/keycloak/keycloak:26.8.4@sha256:787cf57bff6f1b363a17e15bb87e08b9807159c67c22dc643cf794b740157504"

// The realms Keycloak imports when it starts, and their clients. Both realms have the same users and
// clients, so the second is simply another issuer.
const (
	KeycloakRealm      = "crm"
	KeycloakOtherRealm = "other"
	// KeycloakConfidentialClient authenticates with KeycloakClientSecret (client_secret_basic);
	// KeycloakPublicClient has no secret (PKCE only). Both take any redirect URI and require PKCE S256.
	KeycloakConfidentialClient = "crm-confidential"
	KeycloakClientSecret       = "crm-confidential-secret"
	KeycloakPublicClient       = "crm-public"
)

// keycloakHost is the name Keycloak's certificate is for: clients verify against it (Keycloak.TLS)
// whichever address they dial.
const keycloakHost = "keycloak.crm.test"

// keycloakAdmin is the master realm's administrator of the test container.
const (
	keycloakAdmin         = "admin"
	keycloakAdminPassword = "admin-test-password"
)

// KeycloakUser is a user of the test realms.
type KeycloakUser struct {
	Username, Password string
	Email              string
	EmailVerified      bool
	FirstName          string
	LastName           string
}

// The users of every test realm: verified emails in two domains, and one email the provider has not
// verified.
var (
	KeycloakAlice = KeycloakUser{Username: "alice", Password: "alice-test-password", Email: "alice@one.test", EmailVerified: true, FirstName: "Alice", LastName: "Adams"}
	KeycloakBruno = KeycloakUser{Username: "bruno", Password: "bruno-test-password", Email: "bruno@two.test", EmailVerified: true, FirstName: "Bruno", LastName: "Berg"}
	KeycloakCarol = KeycloakUser{Username: "carol", Password: "carol-test-password", Email: "carol@one.test", EmailVerified: false, FirstName: "Carol", LastName: "Clark"}
	KeycloakDora  = KeycloakUser{Username: "dora", Password: "dora-test-password", Email: "dora@one.test", EmailVerified: true, FirstName: "Dora", LastName: "Diaz"}
)

// KeycloakUsers are the users of every test realm.
var KeycloakUsers = []KeycloakUser{KeycloakAlice, KeycloakBruno, KeycloakCarol, KeycloakDora}

// Keycloak is the test run's OpenID Connect provider: Keycloak over HTTPS, with the realms
// KeycloakRealm and KeycloakOtherRealm imported. Tests share it (per package run, as Postgres): each
// uses the users as it likes, but one that changes a realm (its keys) makes a realm of its own
// (NewRealm).
type Keycloak struct {
	// URL is https://host:port, as this process reaches it; an issuer is URL/realms/<realm>.
	URL   string
	roots *x509.CertPool
}

// TLS is a TLS configuration that trusts Keycloak's certificate, for the name it is issued for. Each
// call answers a new one: an HTTP/2 transport adds "h2" to the configuration it is given, and a plain
// transport sharing it would then speak HTTP/1 on a connection that agreed on HTTP/2.
func (k *Keycloak) TLS() *tls.Config { return trustFor(k.roots, keycloakHost) }

var sharedKeycloak struct {
	once sync.Once
	k    *Keycloak
	err  error
}

// NewKeycloak returns the test run's Keycloak, starting it on first use (reused by name like the
// Postgres container).
func NewKeycloak(tb testing.TB) *Keycloak {
	tb.Helper()
	sharedKeycloak.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		sharedKeycloak.k, sharedKeycloak.err = startKeycloak(ctx)
	})
	if sharedKeycloak.err != nil {
		tb.Fatalf("test Keycloak: %v", sharedKeycloak.err)
	}
	return sharedKeycloak.k
}

// The paths in the container: Keycloak imports the realms in its import folder when it starts.
const (
	keycloakCerts  = "/opt/keycloak/conf/"
	keycloakImport = "/opt/keycloak/data/import/"
)

// waitForKeycloak gives Keycloak four minutes to start: it takes over a minute on a busy CI runner. Both
// limits are needed: WithWaitStrategy would end any wait after 60 seconds, whatever the strategy allows.
func waitForKeycloak() testcontainers.CustomizeRequestOption {
	const limit = 4 * time.Minute
	return testcontainers.WithWaitStrategyAndDeadline(limit, wait.ForLog("Listening on:").WithStartupTimeout(limit))
}

func startKeycloak(ctx context.Context) (*Keycloak, error) {
	if err := pinReaper(ctx, os.Getenv, testcontainers.ReadConfig().Config.HubImageNamePrefix); err != nil {
		return nil, err
	}
	// Valid for long: a container reused by name (Ryuk off) keeps the certificate it started with.
	certPEM, keyPEM, caPEM, _, err := testCertificate(keycloakHost, 10*365*24*time.Hour)
	if err != nil {
		return nil, err
	}
	files := []testcontainers.ContainerFile{
		{Reader: bytes.NewReader(certPEM), ContainerFilePath: keycloakCerts + "test-cert.pem", FileMode: 0o644},
		{Reader: bytes.NewReader(keyPEM), ContainerFilePath: keycloakCerts + "test-key.pem", FileMode: 0o644},
		{Reader: bytes.NewReader(caPEM), ContainerFilePath: keycloakCerts + "test-ca.pem", FileMode: 0o644},
	}
	// The realms' definition names the container too: one reused by name never holds older realms.
	digest := sha256.New()
	for _, realm := range []string{KeycloakRealm, KeycloakOtherRealm} {
		doc, merr := json.Marshal(realmDefinition(realm))
		if merr != nil {
			return nil, fmt.Errorf("realm %s: %w", realm, merr)
		}
		digest.Write(doc)
		files = append(files, testcontainers.ContainerFile{Reader: bytes.NewReader(doc), ContainerFilePath: keycloakImport + realm + ".json", FileMode: 0o644})
	}
	ctr, err := runContainer(ctx, func(ctx context.Context) (*testcontainers.DockerContainer, error) {
		return testcontainers.Run(ctx, KeycloakImage,
			testcontainers.WithExposedPorts("8443/tcp"),
			testcontainers.WithFiles(files...),
			testcontainers.WithEnv(map[string]string{
				"KC_BOOTSTRAP_ADMIN_USERNAME": keycloakAdmin,
				"KC_BOOTSTRAP_ADMIN_PASSWORD": keycloakAdminPassword,
			}),
			// Development mode: the issuer follows the host a request names, so it is the address this
			// process reaches the container at.
			testcontainers.WithCmd("start-dev", "--import-realm", "--https-port=8443",
				"--https-certificate-file="+keycloakCerts+"test-cert.pem", "--https-certificate-key-file="+keycloakCerts+"test-key.pem"),
			waitForKeycloak(),
			testcontainers.WithReuseByName(reuseName("keycloak-"+hex.EncodeToString(digest.Sum(nil))[:8], KeycloakImage, os.Getenv)),
		)
	}, nil) // shared by name: never removed between attempts
	if err != nil {
		return nil, fmt.Errorf("start container: %w", err)
	}
	addr, err := reachableAddr(ctx, ctr, "8443/tcp")
	if err != nil {
		return nil, err
	}
	// The certificate the container has: a container reused by name started with an earlier one.
	ca, err := ctr.CopyFileFromContainer(ctx, keycloakCerts+"test-ca.pem")
	if err != nil {
		return nil, fmt.Errorf("read the CA certificate: %w", err)
	}
	defer func() { _ = ca.Close() }() // a read copy leaves nothing to close-check
	caPEM, err = io.ReadAll(ca)
	if err != nil {
		return nil, fmt.Errorf("read the CA certificate: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("the container's CA certificate is no PEM certificate")
	}
	k := &Keycloak{URL: "https://" + addr, roots: roots}
	ready, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := k.waitForRealm(ready, KeycloakRealm); err != nil {
		return nil, err
	}
	return k, nil
}

// trustFor is a TLS configuration that accepts only a certificate for name signed by roots, whatever
// address is dialled. Not by setting ServerName: Keycloak refuses a request whose SNI is not its Host
// (421 Misdirected Request), and the Host must be the address dialled, which its issuers name.
func trustFor(roots *x509.CertPool, name string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// The default verification is replaced, not skipped: VerifyConnection checks the chain and the name.
		InsecureSkipVerify: true, //nolint:gosec // G402: VerifyConnection verifies the certificate instead
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("keycloak sent no certificate")
			}
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, DNSName: name})
			return err //nolint:wrapcheck // the handshake reports it
		},
	}
}

// waitForRealm waits until the realm's discovery document is served: the log line comes a moment
// before the realms answer.
func (k *Keycloak) waitForRealm(ctx context.Context, realm string) error {
	client := k.client(nil)
	target := k.Issuer(realm) + "/.well-known/openid-configuration"
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
		if err != nil {
			return fmt.Errorf("realm %s: %w", realm, err)
		}
		resp, err := client.Do(req)
		last := fmt.Sprint(err)
		if err == nil {
			_ = resp.Body.Close() // only the status matters
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = resp.Status
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("realm %s is not served at %s: %w (last: %s)", realm, target, ctx.Err(), last)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Issuer is the realm's issuer URL.
func (k *Keycloak) Issuer(realm string) string { return k.URL + "/realms/" + realm }

// client is an HTTP client that trusts Keycloak, with the cookie jar (nil: none), following redirects
// only within Keycloak.
func (k *Keycloak) client(jar http.CookieJar) *http.Client {
	host := strings.TrimPrefix(k.URL, "https://")
	return &http.Client{
		Jar: jar, Timeout: 30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: k.TLS()},
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if req.URL.Host != host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// realmDefinition is a test realm: the users, a confidential and a public client.
func realmDefinition(name string) map[string]any {
	users := make([]map[string]any, 0, len(KeycloakUsers))
	for _, u := range KeycloakUsers {
		users = append(users, map[string]any{
			"username": u.Username, "email": u.Email, "emailVerified": u.EmailVerified,
			"firstName": u.FirstName, "lastName": u.LastName, "enabled": true,
			"credentials": []map[string]any{{"type": "password", "value": u.Password, "temporary": false}},
		})
	}
	client := func(id string, public bool) map[string]any {
		c := map[string]any{
			"clientId": id, "enabled": true, "protocol": "openid-connect", "publicClient": public,
			"standardFlowEnabled": true, "directAccessGrantsEnabled": false, "redirectUris": []string{"*"},
			"attributes": map[string]string{"pkce.code.challenge.method": "S256"},
		}
		if !public {
			c["clientAuthenticatorType"], c["secret"] = "client-secret", KeycloakClientSecret
		}
		return c
	}
	return map[string]any{
		"id": name, "realm": name, "enabled": true, "sslRequired": "none",
		"users":   users,
		"clients": []map[string]any{client(KeycloakConfidentialClient, false), client(KeycloakPublicClient, true)},
	}
}

// realmCount names the realms tests make.
var realmCount atomic.Int64

// NewRealm makes a realm of the test's own, like the imported ones (the same users and clients), and
// answers its name; it is deleted when the test ends. For a test that changes a realm (RotateKeys).
func (k *Keycloak) NewRealm(tb testing.TB) string {
	tb.Helper()
	name := fmt.Sprintf("t%d-%d", time.Now().UnixNano(), realmCount.Add(1))
	k.admin(tb, http.MethodPost, "/admin/realms", realmDefinition(name), http.StatusCreated)
	tb.Cleanup(func() { k.admin(tb, http.MethodDelete, "/admin/realms/"+name, nil, http.StatusNoContent) })
	return name
}

// keyPriority orders the keys RotateKeys adds: each one above the last.
var keyPriority atomic.Int64

// RotateKeys gives the realm a new RSA signing key that takes precedence over its others: tokens are
// signed with it from now on, under a key id nobody has seen yet.
func (k *Keycloak) RotateKeys(tb testing.TB, realm string) {
	tb.Helper()
	priority := strconv.FormatInt(1000+keyPriority.Add(1), 10)
	k.admin(tb, http.MethodPost, "/admin/realms/"+realm+"/components", map[string]any{
		"name": "rotated-" + priority, "providerId": "rsa-generated", "providerType": "org.keycloak.keys.KeyProvider", "parentId": realm,
		"config": map[string][]string{"priority": {priority}, "enabled": {"true"}, "active": {"true"}, "algorithm": {"RS256"}},
	}, http.StatusCreated)
}

// admin calls the admin REST API as the master realm's administrator and fails the test unless the
// answer has the status.
func (k *Keycloak) admin(tb testing.TB, method, path string, body any, status int) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := k.client(nil)
	form := url.Values{"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {keycloakAdmin}, "password": {keycloakAdminPassword}}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	k.do(tb, client, k.request(ctx, tb, http.MethodPost, k.URL+"/realms/master/protocol/openid-connect/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode())), http.StatusOK, &token)
	var reader io.Reader = http.NoBody
	if body != nil {
		doc, err := json.Marshal(body)
		if err != nil {
			tb.Fatalf("keycloak admin %s %s: %v", method, path, err)
		}
		reader = bytes.NewReader(doc)
	}
	req := k.request(ctx, tb, method, k.URL+path, "application/json", reader)
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	k.do(tb, client, req, status, nil)
}

func (*Keycloak) request(ctx context.Context, tb testing.TB, method, target, contentType string, body io.Reader) *http.Request {
	tb.Helper()
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		tb.Fatalf("keycloak %s %s: %v", method, target, err)
	}
	req.Header.Set("Content-Type", contentType)
	return req
}

// do sends the request and fails the test unless the answer has the status; into, if not nil, gets the
// answer's JSON.
func (*Keycloak) do(tb testing.TB, client *http.Client, req *http.Request, status int, into any) {
	tb.Helper()
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatalf("keycloak %s %s: %v", req.Method, req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }() // a read body leaves nothing to close-check
	b, _ := io.ReadAll(resp.Body)            // the status decides; a short body only shortens the message
	if resp.StatusCode != status {
		tb.Fatalf("keycloak %s %s: %s %s", req.Method, req.URL.Path, resp.Status, b)
	}
	if into != nil {
		if err := json.Unmarshal(b, into); err != nil {
			tb.Fatalf("keycloak %s %s: %v", req.Method, req.URL.Path, err)
		}
	}
}

// loginForm finds the action of Keycloak's sign-in form.
var loginForm = regexp.MustCompile(`(?s)<form[^>]*\bid="kc-form-login"[^>]*\baction="([^"]+)"`)

// Login signs the user in at the authorization URL as a browser would (a fresh one, without a
// Keycloak session), and answers where Keycloak sends the browser back to: the client's redirect URI
// with the code and the state, or with an error.
func (k *Keycloak) Login(tb testing.TB, authURL string, u *KeycloakUser) *url.URL {
	tb.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		tb.Fatal(err)
	}
	client := k.client(jar)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := client.Do(k.request(ctx, tb, http.MethodGet, authURL, "text/html", http.NoBody))
	if err != nil {
		tb.Fatalf("keycloak sign-in page: %v", err)
	}
	page, _ := io.ReadAll(resp.Body) // a short page fails the match below
	_ = resp.Body.Close()            // read already
	if back := redirectBack(resp); back != nil {
		return back // Keycloak refused before asking (an unknown client or redirect URI)
	}
	m := loginForm.FindSubmatch(page)
	if m == nil {
		tb.Fatalf("keycloak sign-in page: %s, no sign-in form: %.500s", resp.Status, page)
	}
	form := url.Values{"username": {u.Username}, "password": {u.Password}, "credentialId": {""}}
	resp, err = client.Do(k.request(ctx, tb, http.MethodPost, html.UnescapeString(string(m[1])), "application/x-www-form-urlencoded", strings.NewReader(form.Encode())))
	if err != nil {
		tb.Fatalf("keycloak sign-in: %v", err)
	}
	page, _ = io.ReadAll(resp.Body) // for the message below
	_ = resp.Body.Close()           // read already
	back := redirectBack(resp)
	if back == nil {
		tb.Fatalf("keycloak sign-in of %s: %s, not sent back: %.500s", u.Username, resp.Status, page)
	}
	return back
}

// redirectBack is where a redirect out of Keycloak goes; nil for any other answer.
func redirectBack(resp *http.Response) *url.URL {
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return nil
	}
	loc, err := resp.Location()
	if err != nil {
		return nil
	}
	return loc
}
