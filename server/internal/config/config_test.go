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

func TestLoadValid(t *testing.T) {
	env := validEnv()
	env[config.EnvSingleWorkspace] = "acme"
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
	if cfg.BaseDomain != "crm.example.com" || cfg.SingleWorkspace != "acme" {
		t.Errorf("BaseDomain, SingleWorkspace = %q, %q", cfg.BaseDomain, cfg.SingleWorkspace)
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
		{"single workspace not a slug", config.EnvSingleWorkspace, "Acme Corp", "not a workspace slug"},
		{"single workspace trailing hyphen", config.EnvSingleWorkspace, "acme-", "not a workspace slug"},
		{"smtp missing", config.EnvSMTPURL, "", "is required"},
		{"smtp wrong scheme", config.EnvSMTPURL, "http://mail.example.com", "smtp or smtps URL"},
		{"session key missing", config.EnvSessionKey, "", "is required"},
		{"session key not base64", config.EnvSessionKey, "not base64 !!", "is not base64"},
		{"session key too short", config.EnvSessionKey, base64.StdEncoding.EncodeToString([]byte("short")), "too short"},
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
	for _, name := range []string{config.EnvDatabaseURL, config.EnvDatabaseOwner, config.EnvBaseDomain, config.EnvSMTPURL, config.EnvSessionKey} {
		if !strings.Contains(err.Error(), name+": is required") {
			t.Errorf("error %q does not report %s as required", err, name)
		}
	}
}

func TestRedactedForms(t *testing.T) {
	cfg, err := config.Load(getenv(validEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := "config{http_addr=:8080 database_url=postgres://crm_app:xxxxx@db:5432/crm?[REDACTED] " +
		"database_owner_url=postgres://crm_owner:xxxxx@db:5432/crm " +
		"base_domain=crm.example.com single_workspace= smtp_url=smtp://mailer:xxxxx@mail.example.com:587 " +
		"session_key=[REDACTED] otlp_endpoint=}"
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

		forms := leakForms(t, env)
		for _, secret := range []string{dbPass, dbQueryPass, ownerPass, smtpPass, otlpPass, encodedKey} {
			assertNoLeak(t, forms, secret)
		}
	})
}

// A secret that makes its own variable invalid must not appear in that variable's error either.
func TestSecretsNeverInErrors(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		secret := secretGen().Draw(t, "secret")
		name := rapid.SampledFrom([]string{config.EnvDatabaseURL, config.EnvDatabaseOwner, config.EnvSMTPURL, config.EnvSessionKey, config.EnvOTLPEndpoint}).Draw(t, "var")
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
