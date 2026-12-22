package config_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/config"
)

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bytes

func validEnv() map[string]string {
	return map[string]string{ //nolint:gosec // G101: test credentials
		config.EnvDatabaseURL:   "postgres://crm_app:dbpass@db:5432/crm?sslmode=disable",
		config.EnvDatabaseOwner: "postgres://crm_owner:ownerpass@db:5432/crm",
		config.EnvBaseDomain:    "crm.example.com",
		config.EnvSMTPURL:       "smtp://mailer:smtppass@mail.example.com:587",
		config.EnvSessionKey:    testKey,
	}
}

func getenv(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

// TestLoadValid loads a self-hosting configuration (CRM_SINGLE_WORKSPACE with CRM_PUBLIC_URL, no
// CRM_BASE_DOMAIN). It set both CRM_BASE_DOMAIN and CRM_SINGLE_WORKSPACE until decision 2026-12-14
// "Configuration: database required, one of base domain or single workspace, email to stdout without
// SMTP" made them exclusive.
func TestLoadValid(t *testing.T) {
	env := validEnv()
	delete(env, config.EnvBaseDomain)
	env[config.EnvSingleWorkspace] = "acme"
	env[config.EnvPublicURL] = "https://crm.example.com"
	env[config.EnvOTLPEndpoint] = "http://otel-collector:4318"

	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != config.DefaultHTTPAddr {
		t.Errorf("HTTPAddr = %q, want default %q", cfg.HTTPAddr, config.DefaultHTTPAddr)
	}
	if got := cfg.DatabaseURL.Reveal(); got != env[config.EnvDatabaseURL] {
		t.Errorf("DatabaseURL = %q", got)
	}
	if got := cfg.DatabaseOwnerURL.Reveal(); got != env[config.EnvDatabaseOwner] {
		t.Errorf("DatabaseOwnerURL = %q", got)
	}
	if got := cfg.SMTPURL.Reveal(); got != env[config.EnvSMTPURL] {
		t.Errorf("SMTPURL = %q", got)
	}
	if cfg.BaseDomain != "" || cfg.SingleWorkspace != "acme" || cfg.PublicURL != "https://crm.example.com" {
		t.Errorf("BaseDomain, SingleWorkspace, PublicURL = %q, %q, %q", cfg.BaseDomain, cfg.SingleWorkspace, cfg.PublicURL)
	}
	if len(cfg.SessionKey.Bytes()) != 32 {
		t.Errorf("SessionKey has %d bytes, want 32", len(cfg.SessionKey.Bytes()))
	}
	if !cfg.OTLPEndpoint.IsSet() || cfg.OTLPEndpoint.Reveal() != "http://otel-collector:4318" {
		t.Errorf("OTLPEndpoint = %q", cfg.OTLPEndpoint.Reveal())
	}
}

func TestLoadOptionalsUnsetAndOverrides(t *testing.T) {
	env := validEnv()
	env[config.EnvHTTPAddr] = "127.0.0.1:9090"
	env[config.EnvBaseDomain] = "localhost:8080"
	env[config.EnvSessionKey] = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xfb}, 48))

	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.SingleWorkspace != "" || cfg.OTLPEndpoint.IsSet() || cfg.OTLPEndpoint.Reveal() != "" {
		t.Errorf("optional values should be unset: %v", cfg)
	}
	if len(cfg.SessionKey.Bytes()) != 48 {
		t.Errorf("SessionKey has %d bytes, want 48", len(cfg.SessionKey.Bytes()))
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		varName string
		value   string // "" deletes the variable
		reason  string // a fragment of the expected reason
	}{
		{"http addr not host:port", config.EnvHTTPAddr, "8080", "not host:port"},
		{"http addr bad port", config.EnvHTTPAddr, ":99999", "invalid port"},
		{"database missing", config.EnvDatabaseURL, "", "is required"},
		{"database wrong scheme", config.EnvDatabaseURL, "mysql://u:p@db/crm", "postgres or postgresql URL"},
		{"database not a URL", config.EnvDatabaseURL, "postgres://u:p@db:5432/crm\x7f", "not a valid URL"},
		{"database no host", config.EnvDatabaseURL, "postgres:///crm", "must name a host"},
		{"database no name", config.EnvDatabaseURL, "postgres://u:p@db:5432/", "must name a database"},
		{"database bad port", config.EnvDatabaseURL, "postgres://u:p@db:0/crm", "invalid port"},
		{"database owner missing", config.EnvDatabaseOwner, "", "is required"},
		{"database owner wrong scheme", config.EnvDatabaseOwner, "mysql://u:p@db/crm", "postgres or postgresql URL"},
		{"database owner no name", config.EnvDatabaseOwner, "postgres://u:p@db:5432/", "must name a database"},
		{"base domain missing", config.EnvBaseDomain, "", "is required"},
		{"base domain with scheme", config.EnvBaseDomain, "https://crm.example.com", "not a lower-case domain"},
		{"base domain upper case", config.EnvBaseDomain, "CRM.example.com", "not a lower-case domain"},
		{"base domain bad port", config.EnvBaseDomain, "crm.example.com:http", "not a lower-case domain"},
		{"base domain empty label", config.EnvBaseDomain, "crm..example.com", "not a lower-case domain"},
		{"base domain too long", config.EnvBaseDomain, strings.Repeat("a.", 127) + "com", "not a lower-case domain"},
		{"single workspace with base domain", config.EnvSingleWorkspace, "acme", "cannot be set together with CRM_BASE_DOMAIN"},
		{"public url in hosted mode", config.EnvPublicURL, "https://crm.example.com", "is used only with CRM_SINGLE_WORKSPACE"},
		{"single workspace not a slug", config.EnvSingleWorkspace, "Acme Corp", "not a workspace slug"},
		{"single workspace trailing hyphen", config.EnvSingleWorkspace, "acme-", "not a workspace slug"},
		{"smtp wrong scheme", config.EnvSMTPURL, "http://mail.example.com", "smtp or smtps URL"},
		{"smtp sender not an address", config.EnvSMTPURL, "smtp://mail:587?from=not-an-address", "from parameter"},
		{"smtp sender with a line break", config.EnvSMTPURL, "smtp://mail:587?from=a%40b.c%0d%0aBcc:%20d%40e.f", "from parameter"},
		{"session key missing", config.EnvSessionKey, "", "is required"},
		{"session key not base64", config.EnvSessionKey, "not base64 !!", "is not base64"},
		{"session key too short", config.EnvSessionKey, base64.StdEncoding.EncodeToString([]byte("short")), "too short"},
		{"ingest key not base64", config.EnvIngestKey, "not base64 !!", "is not base64"},
		{"ingest key too short", config.EnvIngestKey, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 31)), "too short"},
		{"ingest key is the session key", config.EnvIngestKey, testKey, "must not be the same key as CRM_SESSION_KEY"},
		{"ingest key is the session key in another alphabet", config.EnvIngestKey, "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY", "must not be the same key as CRM_SESSION_KEY"},
		{"otlp wrong scheme", config.EnvOTLPEndpoint, "grpc://collector:4317", "http or https URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := validEnv()
			if tt.value == "" {
				delete(env, tt.varName)
			} else {
				env[tt.varName] = tt.value
			}
			_, err := config.Load(getenv(env))
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}
			var fe *config.FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("error %v is not a *FieldError", err)
			}
			if fe.Var != tt.varName || !strings.Contains(fe.Reason, tt.reason) {
				t.Errorf("got %v, want %s with reason containing %q", fe, tt.varName, tt.reason)
			}
			if !strings.Contains(err.Error(), tt.varName+": ") {
				t.Errorf("error %q does not name %s", err, tt.varName)
			}
		})
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := config.Load(getenv(map[string]string{}))
	if err == nil {
		t.Fatal("Load succeeded on an empty environment")
	}
	for _, name := range []string{config.EnvDatabaseURL, config.EnvDatabaseOwner, config.EnvBaseDomain, config.EnvSessionKey} {
		if !strings.Contains(err.Error(), name+": is required") {
			t.Errorf("error %q does not report %s as required", err, name)
		}
	}
	if strings.Contains(err.Error(), config.EnvSMTPURL) {
		t.Errorf("error %q reports the optional %s", err, config.EnvSMTPURL)
	}
}

// CRM_SMTP_URL is optional (docs/SPEC.md §4.6; decision 2026-12-14 "Configuration: database required,
// one of base domain or single workspace, email to stdout without SMTP"; was
// docs/assumptions/foundation.md#a1): without it the configuration loads, with SMTPURL unset, and
// emails go to stdout. Regression: it was required.
func TestLoadWithoutSMTP(t *testing.T) {
	env := validEnv()
	delete(env, config.EnvSMTPURL)
	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load without %s: %v", config.EnvSMTPURL, err)
	}
	if cfg.SMTPURL.IsSet() || cfg.SMTPURL.Reveal() != "" || cfg.SMTPURL.String() != "" {
		t.Errorf("SMTPURL = %q, want unset", cfg.SMTPURL.String())
	}
	if !strings.Contains(cfg.String(), "smtp_url= ") {
		t.Errorf("printed form %q does not show smtp_url as empty", cfg.String())
	}
}

func TestRedactedForms(t *testing.T) {
	cfg, err := config.Load(getenv(validEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := "config{http_addr=:8080 database_url=postgres://crm_app:xxxxx@db:5432/crm?[REDACTED] " +
		"database_owner_url=postgres://crm_owner:xxxxx@db:5432/crm " +
		"base_domain=crm.example.com single_workspace= public_url= smtp_url=smtp://mailer:xxxxx@mail.example.com:587 " +
		"session_key=[REDACTED] ingest_key= query_tool_off=false oidc_private_issuers=false otlp_endpoint=}" // ingest_key: docs/SPEC.md §4.6 adds CRM_INGEST_KEY (task inbound/06); query_tool_off: §4.6 adds CRM_QUERY_TOOL (task managed-postgres/01); oidc_private_issuers: §4.6 adds CRM_OIDC_PRIVATE_ISSUERS (task auth/01)
	if got := cfg.String(); got != want {
		t.Errorf("String() =\n%s\nwant\n%s", got, want)
	}
	if got := fmt.Sprintf("%#v", cfg); got != want {
		t.Errorf("%%#v = %s", got)
	}
	const wantSecrets = "smtp://mailer:xxxxx@mail.example.com:587 [REDACTED]" //nolint:gosec // G101: the redacted form, no credential
	if got := fmt.Sprintf("%#v %#v", cfg.SMTPURL, cfg.SessionKey); got != wantSecrets {
		t.Errorf("%%#v of the secret types = %s", got)
	}
	if got := (config.SessionKey{}).String(); got != "" {
		t.Errorf("unset SessionKey String() = %q", got)
	}

	env := validEnv()
	env[config.EnvSMTPURL] = "smtp://mail.example.com:25"
	env[config.EnvDatabaseURL] = "postgres://crm@db/crm"
	cfg, err = config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.SMTPURL.String(); got != "smtp://mail.example.com:25" {
		t.Errorf("SMTP without credentials = %q", got)
	}
	if got := cfg.DatabaseURL.String(); got != "postgres://crm@db/crm" {
		t.Errorf("database URL without password = %q", got)
	}
}

// The forms a secret could leak through: every printed and logged form of the configuration, and the
// error of a configuration that fails to load.
func leakForms(t *rapid.T, env map[string]string) []string {
	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var js, text bytes.Buffer
	slog.New(slog.NewJSONHandler(&js, nil)).Info("config", "config", cfg,
		"db", cfg.DatabaseURL, "owner", cfg.DatabaseOwnerURL, "smtp", cfg.SMTPURL, "key", cfg.SessionKey)
	slog.New(slog.NewTextHandler(&text, nil)).Info("config", "config", cfg)
	forms := []string{
		cfg.String(), js.String(), text.String(),
		fmt.Sprintf("%v %+v %#v %s", cfg, cfg, cfg, cfg),
		fmt.Sprintf("%v %v %v %v %v", cfg.DatabaseURL, cfg.DatabaseOwnerURL, cfg.SMTPURL, cfg.SessionKey, cfg.OTLPEndpoint),
	}

	// The same secrets in a configuration that fails on another variable.
	broken := map[string]string{}
	for k, v := range env {
		broken[k] = v
	}
	broken[config.EnvBaseDomain] = "Not A Domain"
	_, err = config.Load(getenv(broken))
	if err == nil {
		t.Fatal("Load succeeded on an invalid base domain")
	}
	return append(forms, err.Error())
}

// encodings returns the ways s can appear once put into a URL or JSON.
func encodings(s string) []string {
	out := []string{s, url.QueryEscape(s), url.PathEscape(s), url.UserPassword("u", s).String()[2:]}
	for i, e := range out {
		out[i] = strings.TrimSpace(e)
	}
	return out
}

func assertNoLeak(t *rapid.T, forms []string, secret string) {
	for _, form := range forms {
		for _, enc := range encodings(secret) {
			if enc != "" && strings.Contains(form, enc) {
				t.Fatalf("secret %q (as %q) leaked into %q", secret, enc, form)
			}
		}
	}
}

// secretGen produces secrets that cannot occur by chance in the rest of the output: the marker makes
// a match a leak, the random tail covers characters that need escaping in URLs and JSON.
func secretGen() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return "s3cr3t" + rapid.StringN(1, 40, -1).Draw(t, "tail")
	})
}

func TestSecretsNeverInPrintedForms(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbPass := secretGen().Draw(t, "dbPass")
		dbQueryPass := secretGen().Draw(t, "dbQueryPass")
		ownerPass := secretGen().Draw(t, "ownerPass")
		smtpPass := secretGen().Draw(t, "smtpPass")
		otlpPass := secretGen().Draw(t, "otlpPass")
		key := rapid.SliceOfN(rapid.Byte(), 32, 96).Draw(t, "key")
		encodedKey := base64.StdEncoding.EncodeToString(key)

		db := url.URL{
			Scheme: "postgres", User: url.UserPassword("crm", dbPass), Host: "db:5432", Path: "/crm",
			RawQuery: url.Values{"password": {dbQueryPass}}.Encode(),
		}
		smtp := url.URL{Scheme: "smtps", User: url.UserPassword("mailer", smtpPass), Host: "mail.example.com:465"}
		otlp := url.URL{Scheme: "https", User: url.UserPassword("otel", otlpPass), Host: "collector:4318"}
		env := validEnv()
		env[config.EnvDatabaseURL] = db.String()
		env[config.EnvDatabaseOwner] = (&url.URL{Scheme: "postgresql", User: url.UserPassword("crm_owner", ownerPass), Host: "db", Path: "/crm"}).String()
		env[config.EnvSMTPURL] = smtp.String()
		env[config.EnvOTLPEndpoint] = otlp.String()
		env[config.EnvSessionKey] = encodedKey
		ingestKey := rapid.SliceOfN(rapid.Byte(), 32, 96).Filter(func(b []byte) bool { return !bytes.Equal(b, key) }).Draw(t, "ingestKey")
		encodedIngestKey := base64.RawURLEncoding.EncodeToString(ingestKey)
		env[config.EnvIngestKey] = encodedIngestKey

		forms := leakForms(t, env)
		for _, secret := range []string{dbPass, dbQueryPass, ownerPass, smtpPass, otlpPass, encodedKey, encodedIngestKey} {
			assertNoLeak(t, forms, secret)
		}
	})
}

// A secret that makes its own variable invalid must not appear in that variable's error either.
func TestSecretsNeverInErrors(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		secret := secretGen().Draw(t, "secret")
		name := rapid.SampledFrom([]string{config.EnvDatabaseURL, config.EnvDatabaseOwner, config.EnvSMTPURL, config.EnvSessionKey, config.EnvIngestKey, config.EnvOTLPEndpoint}).Draw(t, "var")
		value := rapid.SampledFrom([]string{
			"ftp://u:" + url.QueryEscape(secret) + "@host/db",       // wrong scheme
			"postgres://u:" + url.QueryEscape(secret) + "@:5432/db", // no host
			secret + "\x7f", // not a URL, not base64
			"postgres://u:" + url.QueryEscape(secret) + "@host:0/db", // bad port
		}).Draw(t, "value")
		env := validEnv()
		env[name] = value
		_, err := config.Load(getenv(env))
		if err == nil {
			return // a value that happens to be valid for this variable proves nothing here
		}
		assertNoLeak(t, []string{err.Error()}, secret)
		if strings.Contains(err.Error(), value) {
			t.Fatalf("value of %s leaked into %q", name, err)
		}
	})
}

func TestLoadDatabaseOwnerURL(t *testing.T) {
	env := map[string]string{config.EnvDatabaseOwner: "postgres://crm_owner:ownerpass@db/crm"} //nolint:gosec // G101: test credential
	u, err := config.LoadDatabaseOwnerURL(getenv(env))
	if err != nil || u.Reveal() != env[config.EnvDatabaseOwner] {
		t.Errorf("LoadDatabaseOwnerURL = %q, %v", u.Reveal(), err)
	}
	noName := map[string]string{config.EnvDatabaseOwner: "postgres://crm_owner:ownerpass@db/"} //nolint:gosec // G101: test credential
	_, err = config.LoadDatabaseOwnerURL(getenv(noName))
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Var != config.EnvDatabaseOwner || strings.Contains(err.Error(), "ownerpass") {
		t.Errorf("LoadDatabaseOwnerURL without a database name: %v", err)
	}
}

func TestLoadDatabaseURL(t *testing.T) {
	env := map[string]string{config.EnvDatabaseURL: "postgres://crm_app:apppass@db/crm"} //nolint:gosec // G101: test credential
	u, err := config.LoadDatabaseURL(getenv(env))
	if err != nil || u.Reveal() != env[config.EnvDatabaseURL] {
		t.Errorf("LoadDatabaseURL = %q, %v", u.Reveal(), err)
	}
	_, err = config.LoadDatabaseURL(getenv(map[string]string{config.EnvDatabaseOwner: env[config.EnvDatabaseURL]}))
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Var != config.EnvDatabaseURL {
		t.Errorf("LoadDatabaseURL without CRM_DATABASE_URL: %v", err)
	}
}

// CRM_PUBLIC_URL is an http:// or https:// origin (docs/SPEC.md §4.6): scheme, host and port only. It
// is checked in self-hosting mode, where it is required (decision 2026-12-14 "Configuration: database
// required, one of base domain or single workspace, email to stdout without SMTP"; it was optional, so
// this test also accepted it unset, and set in hosted mode, before).
func TestLoadPublicURL(t *testing.T) {
	selfHosting := func() map[string]string {
		env := validEnv()
		delete(env, config.EnvBaseDomain)
		env[config.EnvSingleWorkspace] = "acme"
		return env
	}
	for raw, want := range map[string]string{
		"https://crm.example.com":  "https://crm.example.com",
		"https://crm.example.com/": "https://crm.example.com",
		"http://localhost:8080":    "http://localhost:8080",
		"http://127.0.0.1:8080":    "http://127.0.0.1:8080",
	} {
		env := selfHosting()
		env[config.EnvPublicURL] = raw
		cfg, err := config.Load(getenv(env))
		if err != nil || cfg.PublicURL != want {
			t.Errorf("%q: %q, %v; want %q", raw, cfg.PublicURL, err, want)
		}
	}
	for _, raw := range []string{"crm.example.com", "ftp://crm.example.com", "https://", "https://crm.example.com/app", "https://u:p@crm.example.com", "https://crm.example.com?x=1", "https://CRM.example.com", "https://crm.example.com#x"} {
		env := selfHosting()
		env[config.EnvPublicURL] = raw
		var fe *config.FieldError
		if _, err := config.Load(getenv(env)); !errors.As(err, &fe) || fe.Var != config.EnvPublicURL {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// crmd admin create-workspace needs the origin of the set-password link: the base domain, or the
// single workspace with its public URL.
func TestLoadLinkOrigin(t *testing.T) {
	ok := []map[string]string{
		{config.EnvBaseDomain: "crm.example.com"},
		{config.EnvSingleWorkspace: "acme", config.EnvPublicURL: "https://crm.example.com/"},
	}
	for _, env := range ok {
		o, err := config.LoadLinkOrigin(getenv(env))
		if err != nil || o.BaseDomain != env[config.EnvBaseDomain] || o.SingleWorkspace != env[config.EnvSingleWorkspace] {
			t.Errorf("%v: %+v, %v", env, o, err)
		}
	}
	for _, env := range []map[string]string{
		{},
		{config.EnvSingleWorkspace: "acme"},
		{config.EnvBaseDomain: "crm.example.com", config.EnvSingleWorkspace: "acme", config.EnvPublicURL: "https://crm.example.com"},
		{config.EnvBaseDomain: "crm.example.com", config.EnvPublicURL: "https://crm.example.com"},
		{config.EnvBaseDomain: "Not A Domain"},
		{config.EnvSingleWorkspace: "-acme", config.EnvPublicURL: "https://crm.example.com"},
		{config.EnvBaseDomain: "crm.example.com", config.EnvPublicURL: "crm.example.com"},
	} {
		if _, err := config.LoadLinkOrigin(getenv(env)); err == nil {
			t.Errorf("%v accepted", env)
		}
	}
}

// CRM_SMTP_URL's from parameter, the sender, is checked at start with everything else (docs/SPEC.md
// §4.6): a valid one is accepted, an invalid one is reported naming the variable and never the URL,
// which can hold a password.
func TestLoadSMTPSender(t *testing.T) {
	env := validEnv()
	env[config.EnvSMTPURL] = "smtp://u:smtp-secret@mail:587?from=CRM%20%3Ccrm%40example.com%3E"
	if _, err := config.Load(getenv(env)); err != nil {
		t.Errorf("a valid sender: %v", err)
	}
	env[config.EnvSMTPURL] = "smtp://u:smtp-secret@mail:587?from=nobody"
	_, err := config.Load(getenv(env))
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Var != config.EnvSMTPURL || strings.Contains(err.Error(), "smtp-secret") || strings.Contains(err.Error(), "nobody") {
		t.Errorf("an invalid sender: %v", err)
	}
}

// The slug rule (docs/SPEC.md §4.4), shared by the configuration, workspace creation and host
// resolution: 1 to 63 lower-case letters, digits and hyphens, no hyphen at either end.
func TestValidSlug(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`[a-z0-9-]{0,70}`).Draw(t, "s")
		want := len(s) >= 1 && len(s) <= 63 && s[0] != '-' && s[len(s)-1] != '-'
		if got := config.ValidSlug(s); got != want {
			t.Fatalf("ValidSlug(%q) = %v, want %v", s, got, want)
		}
	})
	for _, bad := range []string{"Acme", "acme corp", "acme.corp", "ac_me"} {
		if config.ValidSlug(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The link-origin rule: a base domain, or a single workspace with a public URL.
func TestLinkOriginValidate(t *testing.T) {
	for o, want := range map[config.LinkOrigin]error{
		{BaseDomain: "crm.example.com"}:                                 nil,
		{SingleWorkspace: "acme", PublicURL: "https://crm.example.com"}: nil,
		{SingleWorkspace: "acme"}:                                       config.ErrNoLinkOrigin,
		// Self-hosting links point to CRM_PUBLIC_URL only, never to a base domain set alongside (foundation/09, A39).
		{SingleWorkspace: "acme", BaseDomain: "crm.example.com"}: config.ErrNoLinkOrigin,
		{PublicURL: "https://crm.example.com"}:                   config.ErrNoLinkOrigin,
		{}:                                                       config.ErrNoLinkOrigin,
	} {
		if err := o.Validate(); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("%+v: %v, want %v", o, err, want)
		}
	}
}

// Exactly one of CRM_BASE_DOMAIN (hosted) and CRM_SINGLE_WORKSPACE (self-hosting) is set, and
// CRM_PUBLIC_URL is set exactly with CRM_SINGLE_WORKSPACE (docs/SPEC.md §4.6; decision 2026-12-14
// "Configuration: database required, one of base domain or single workspace, email to stdout without
// SMTP"). Load and LoadLinkOrigin agree on every combination, and a refusal names one of the three.
func TestLoadMode(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		base := rapid.Bool().Draw(t, "base")
		single := rapid.Bool().Draw(t, "single")
		public := rapid.Bool().Draw(t, "public")
		env := validEnv()
		delete(env, config.EnvBaseDomain)
		link := map[string]string{}
		set := func(k, v string) { env[k], link[k] = v, v }
		if base {
			set(config.EnvBaseDomain, "crm.example.com")
		}
		if single {
			set(config.EnvSingleWorkspace, "acme")
		}
		if public {
			set(config.EnvPublicURL, "https://crm.example.com")
		}
		want := base != single && public == single

		cfg, err := config.Load(getenv(env))
		if (err == nil) != want {
			t.Fatalf("base=%v single=%v public=%v: Load error %v, want ok=%v", base, single, public, err, want)
		}
		if _, lerr := config.LoadLinkOrigin(getenv(link)); (lerr == nil) != want {
			t.Fatalf("base=%v single=%v public=%v: LoadLinkOrigin error %v, want ok=%v", base, single, public, lerr, want)
		}
		if want {
			if verr := cfg.LinkOrigin().Validate(); verr != nil {
				t.Fatalf("a loaded origin does not validate: %v", verr)
			}
			return
		}
		var fe *config.FieldError
		if !errors.As(err, &fe) {
			t.Fatalf("Load error %v is not a FieldError", err)
		}
		switch fe.Var {
		case config.EnvBaseDomain, config.EnvSingleWorkspace, config.EnvPublicURL:
		default:
			t.Fatalf("refusal names %s", fe.Var)
		}
	})
}

// Self-hosting without CRM_PUBLIC_URL is refused, naming CRM_PUBLIC_URL; an invalid CRM_PUBLIC_URL is
// reported as invalid, not also as missing.
func TestLoadSingleWorkspaceNeedsPublicURL(t *testing.T) {
	env := validEnv()
	delete(env, config.EnvBaseDomain)
	env[config.EnvSingleWorkspace] = "acme"
	_, err := config.Load(getenv(env))
	if err == nil || !strings.Contains(err.Error(), config.EnvPublicURL+": is required with "+config.EnvSingleWorkspace) {
		t.Errorf("without CRM_PUBLIC_URL: %v", err)
	}
	env[config.EnvPublicURL] = "crm.example.com"
	_, err = config.Load(getenv(env))
	if err == nil || strings.Contains(err.Error(), "is required") || !strings.Contains(err.Error(), "not an http:// or https:// URL") {
		t.Errorf("with an invalid CRM_PUBLIC_URL: %v", err)
	}
}

// CRM_INGEST_KEY (docs/SPEC.md §4.6, §3.10): at least 32 random bytes in base64, any alphabet, kept out
// of every printed form; unset, ingest is off and the configuration still loads (assumed 2026-12-15,
// not confirmed; docs/assumptions/inbound.md#a22).
func TestLoadIngestKey(t *testing.T) {
	env := validEnv()
	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatalf("Load without %s: %v", config.EnvIngestKey, err)
	}
	if cfg.IngestKey.IsSet() || len(cfg.IngestKey.Bytes()) != 0 || cfg.IngestKey.String() != "" {
		t.Errorf("IngestKey = %q, want unset", cfg.IngestKey.String())
	}

	raw := bytes.Repeat([]byte{0xfa}, 40)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		env[config.EnvIngestKey] = enc.EncodeToString(raw)
		cfg, err = config.Load(getenv(env))
		if err != nil {
			t.Fatalf("Load with %s: %v", config.EnvIngestKey, err)
		}
		if !cfg.IngestKey.IsSet() || !bytes.Equal(cfg.IngestKey.Bytes(), raw) {
			t.Errorf("IngestKey has %d bytes, want the 40 configured", len(cfg.IngestKey.Bytes()))
		}
		if got := fmt.Sprintf("%v %#v", cfg.IngestKey, cfg.IngestKey); got != "[REDACTED] [REDACTED]" {
			t.Errorf("printed IngestKey = %q", got)
		}
		if !strings.Contains(cfg.String(), "ingest_key=[REDACTED]") || strings.Contains(cfg.String(), env[config.EnvIngestKey]) {
			t.Errorf("printed form %q does not redact the ingest key", cfg.String())
		}
	}
}

// CRM_QUERY_TOOL (docs/SPEC.md §4.6; docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md):
// unset or on, the query tool is on; off switches it off; anything else is refused, for the server and
// for crmd admin migrate alike.
func TestLoadQueryTool(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		off, ok bool
	}{{"", false, true}, {"on", false, true}, {"off", true, true}, {"OFF", false, false}, {"false", false, false}, {"0", false, false}} {
		env := validEnv()
		env[config.EnvQueryTool] = tc.raw
		cfg, err := config.Load(getenv(env))
		off, lerr := config.LoadQueryToolOff(getenv(env))
		if (err == nil) != tc.ok || (lerr == nil) != tc.ok || cfg.QueryToolOff != tc.off || off != tc.off {
			t.Errorf("%q: Load = off %v, %v; LoadQueryToolOff = %v, %v; want off %v, ok %v", tc.raw, cfg.QueryToolOff, err, off, lerr, tc.off, tc.ok)
		}
		var fe *config.FieldError
		if !tc.ok && (!errors.As(err, &fe) || fe.Var != config.EnvQueryTool || !errors.As(lerr, &fe) || fe.Var != config.EnvQueryTool) {
			t.Errorf("%q: errors %v and %v, want CRM_QUERY_TOOL's", tc.raw, err, lerr)
		}
	}
}

// Whatever CRM_QUERY_TOOL holds, it is accepted exactly when it is empty, on or off, and the tool is
// off exactly for off.
func TestQueryToolProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.OneOf(rapid.SampledFrom([]string{"", "on", "off"}), rapid.String()).Draw(t, "raw")
		off, err := config.LoadQueryToolOff(getenv(map[string]string{config.EnvQueryTool: raw}))
		valid := raw == "" || raw == "on" || raw == "off"
		if (err == nil) != valid || off != (raw == "off") {
			t.Fatalf("%q: off %v, err %v", raw, off, err)
		}
	})
}

// CRM_OIDC_PRIVATE_ISSUERS (docs/SPEC.md §4.6; docs/proposals/auth.md Q9): unset or off, OpenID
// Connect providers are reached on public addresses only; on allows private ones; anything else is a
// start error naming the variable, reported with the other problems.
func TestLoadOIDCPrivateIssuers(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		on, ok bool
	}{{"", false, true}, {"off", false, true}, {"on", true, true}, {"ON", false, false}, {"true", false, false}, {"1", false, false}, {" on", false, false}} {
		env := validEnv()
		env[config.EnvOIDCPrivate] = tc.raw
		cfg, err := config.Load(getenv(env))
		if (err == nil) != tc.ok || cfg.OIDCPrivateIssuers != tc.on {
			t.Errorf("%q: on %v, %v; want on %v, ok %v", tc.raw, cfg.OIDCPrivateIssuers, err, tc.on, tc.ok)
		}
		var fe *config.FieldError
		if !tc.ok && (!errors.As(err, &fe) || fe.Var != config.EnvOIDCPrivate || !strings.Contains(err.Error(), config.EnvOIDCPrivate)) {
			t.Errorf("%q: %v, want an error naming %s", tc.raw, err, config.EnvOIDCPrivate)
		}
	}
	env := validEnv()
	env[config.EnvOIDCPrivate], env[config.EnvQueryTool] = "yes", "no"
	_, err := config.Load(getenv(env))
	if err == nil || !strings.Contains(err.Error(), config.EnvOIDCPrivate) || !strings.Contains(err.Error(), config.EnvQueryTool) {
		t.Errorf("two bad switches: %v, want both named", err)
	}
	env[config.EnvOIDCPrivate], env[config.EnvQueryTool] = "on", ""
	if cfg, err := config.Load(getenv(env)); err != nil || !strings.Contains(cfg.String(), "oidc_private_issuers=true") {
		t.Errorf("on: %v, printed %s", err, cfg.String())
	}
}

// Whatever CRM_OIDC_PRIVATE_ISSUERS holds, it is accepted exactly when it is empty, on or off, and
// private issuers are allowed exactly for on.
func TestOIDCPrivateIssuersProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.OneOf(rapid.SampledFrom([]string{"", "on", "off"}), rapid.String()).Draw(t, "raw")
		env := validEnv()
		env[config.EnvOIDCPrivate] = raw
		cfg, err := config.Load(getenv(env))
		valid := raw == "" || raw == "on" || raw == "off"
		if (err == nil) != valid || cfg.OIDCPrivateIssuers != (raw == "on") {
			t.Fatalf("%q: on %v, err %v", raw, cfg.OIDCPrivateIssuers, err)
		}
	})
}
