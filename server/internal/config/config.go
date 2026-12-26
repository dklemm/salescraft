// Package config loads crmd's configuration from environment variables, validates it at start and
// keeps secrets out of its printed and logged forms (CLAUDE.md "Observable, with quiet logs").
package config

import (
	"crypto/hmac"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Environment variable names. The deployment sets exactly these (docs/SPEC.md §4.6).
const (
	EnvHTTPAddr        = "CRM_HTTP_ADDR"
	EnvDatabaseURL     = "CRM_DATABASE_URL"
	EnvDatabaseOwner   = "CRM_DATABASE_OWNER_URL"
	EnvBaseDomain      = "CRM_BASE_DOMAIN"
	EnvSingleWorkspace = "CRM_SINGLE_WORKSPACE"
	EnvPublicURL       = "CRM_PUBLIC_URL"
	EnvSMTPURL         = "CRM_SMTP_URL"
	EnvSessionKey      = "CRM_SESSION_KEY"
	EnvIngestKey       = "CRM_INGEST_KEY"
	EnvQueryTool       = "CRM_QUERY_TOOL"
	EnvOIDCPrivate     = "CRM_OIDC_PRIVATE_ISSUERS"
	EnvOTLPEndpoint    = "OTEL_EXPORTER_OTLP_ENDPOINT"
)

// DefaultHTTPAddr is the listen address when CRM_HTTP_ADDR is unset.
const DefaultHTTPAddr = ":8080"

// MinSessionKeyBytes is the shortest session key accepted, after base64 decoding.
const MinSessionKeyBytes = 32

// MinIngestKeyBytes is the shortest ingest key accepted, after base64 decoding.
const MinIngestKeyBytes = 32

const redacted = "[REDACTED]"

// Config is crmd's validated configuration. Its String, GoString and LogValue forms never contain a
// secret; the secrets are reachable only through SecretURL.Reveal and SecretKey.Bytes.
type Config struct {
	// HTTPAddr is the address the HTTP server listens on (host:port).
	HTTPAddr string
	// DatabaseURL is the Postgres connection URL of the app role (crm_app); it may hold a password.
	DatabaseURL SecretURL
	// DatabaseOwnerURL is the Postgres connection URL of the migration owner, which owns the tables; it
	// may hold a password.
	DatabaseOwnerURL SecretURL
	// BaseDomain is the domain workspaces are served under (<slug>.<BaseDomain>), optionally with a port.
	BaseDomain string
	// SingleWorkspace, when set, is the slug of the only workspace (self-hosting mode).
	SingleWorkspace string
	// PublicURL is the origin (scheme://host[:port]) links in emails point to in self-hosting mode.
	PublicURL string
	// SMTPURL is the mail server for invites and password resets; it may hold a password. Unset
	// (IsSet false), emails are written to stdout instead of sent.
	SMTPURL SecretURL
	// SessionKey signs session and CSRF tokens.
	SessionKey SessionKey
	// IngestKey is what the signing secrets of the products' ingest keys are derived from (docs/SPEC.md
	// §3.10). Unset (IsSet false), product ingest is off: no ingest key can be created and the ingest
	// endpoint answers 503 (assumed 2026-12-15, not confirmed; docs/assumptions/inbound.md#a22).
	IngestKey SecretKey
	// QueryToolOff is CRM_QUERY_TOOL=off: the server runs without the query tool (docs/SPEC.md
	// R-3.13.10), for a Postgres without a superuser to make the query role safe (§4.4). Unset or `on`,
	// the tool is on.
	QueryToolOff bool
	// OIDCPrivateIssuers is CRM_OIDC_PRIVATE_ISSUERS=on: a workspace's OpenID Connect provider may be
	// on a private address (a Keycloak on the office network). Unset or `off`, crmd reaches providers
	// on public addresses only, so no workspace admin can make it reach internal ones (docs/SPEC.md
	// §4.6; docs/proposals/auth.md Q9).
	OIDCPrivateIssuers bool
	// OTLPEndpoint is the OpenTelemetry collector's base URL; unset means telemetry is not exported.
	OTLPEndpoint SecretURL
}

// FieldError is a missing or invalid environment variable. It never carries a secret value.
type FieldError struct {
	Var    string
	Reason string
}

func (e *FieldError) Error() string { return e.Var + ": " + e.Reason }

// Load reads and validates the configuration through getenv (os.Getenv in production). An empty value
// counts as unset. All problems are reported together, joined, each as a *FieldError.
func Load(getenv func(string) string) (Config, error) {
	var (
		cfg  Config
		errs []error
	)
	fail := func(name, reason string) { errs = append(errs, &FieldError{Var: name, Reason: reason}) }

	cfg.HTTPAddr = getenv(EnvHTTPAddr)
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = DefaultHTTPAddr
	}
	if reason := checkListenAddr(cfg.HTTPAddr); reason != "" {
		fail(EnvHTTPAddr, reason)
	}

	var reason string
	if cfg.DatabaseURL, reason = parseDatabaseURL(getenv(EnvDatabaseURL)); reason != "" {
		fail(EnvDatabaseURL, reason)
	}
	if cfg.DatabaseOwnerURL, reason = parseDatabaseURL(getenv(EnvDatabaseOwner)); reason != "" {
		fail(EnvDatabaseOwner, reason)
	}

	origin, originErrs := loadLinkOrigin(getenv)
	errs = append(errs, originErrs...)
	cfg.BaseDomain, cfg.SingleWorkspace, cfg.PublicURL = origin.BaseDomain, origin.SingleWorkspace, origin.PublicURL

	if cfg.SMTPURL, reason = parseSMTPURL(getenv(EnvSMTPURL)); reason != "" {
		fail(EnvSMTPURL, reason)
	}

	if cfg.SessionKey, reason = parseSessionKey(getenv(EnvSessionKey)); reason != "" {
		fail(EnvSessionKey, reason)
	}
	if cfg.IngestKey, reason = parseIngestKey(getenv(EnvIngestKey), cfg.SessionKey); reason != "" {
		fail(EnvIngestKey, reason)
	}
	if cfg.QueryToolOff, reason = parseQueryTool(getenv(EnvQueryTool)); reason != "" {
		fail(EnvQueryTool, reason)
	}
	if cfg.OIDCPrivateIssuers, reason = parseOnOff(getenv(EnvOIDCPrivate), false); reason != "" {
		fail(EnvOIDCPrivate, reason)
	}

	if cfg.OTLPEndpoint, reason = parseURL(getenv(EnvOTLPEndpoint), false, "http", "https"); reason != "" {
		fail(EnvOTLPEndpoint, reason)
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// LoadDatabaseOwnerURL reads only CRM_DATABASE_OWNER_URL, for `crmd admin migrate`, which needs
// nothing else but CRM_QUERY_TOOL (LoadQueryToolOff).
func LoadDatabaseOwnerURL(getenv func(string) string) (SecretURL, error) {
	return loadDatabaseURL(getenv, EnvDatabaseOwner)
}

// LoadDatabaseURL reads only CRM_DATABASE_URL, for the operator commands that work as the app role
// (`crmd admin create-workspace`).
func LoadDatabaseURL(getenv func(string) string) (SecretURL, error) {
	return loadDatabaseURL(getenv, EnvDatabaseURL)
}

// LoadQueryToolOff reads only CRM_QUERY_TOOL, for `crmd admin migrate`: whether the database is
// migrated for a server without the query tool.
func LoadQueryToolOff(getenv func(string) string) (bool, error) {
	off, reason := parseQueryTool(getenv(EnvQueryTool))
	if reason != "" {
		return false, fmt.Errorf("invalid configuration: %w", &FieldError{Var: EnvQueryTool, Reason: reason})
	}
	return off, nil
}

// parseQueryTool reads CRM_QUERY_TOOL: `on` (or unset) or `off`.
func parseQueryTool(raw string) (off bool, reason string) {
	on, reason := parseOnOff(raw, true)
	return !on, reason
}

// parseOnOff reads a switch: `on` or `off`, unset is unset.
func parseOnOff(raw string, unset bool) (on bool, reason string) {
	switch raw {
	case "":
		return unset, ""
	case "on":
		return true, ""
	case "off":
		return false, ""
	default:
		return unset, "must be on or off"
	}
}

func loadDatabaseURL(getenv func(string) string, name string) (SecretURL, error) {
	u, reason := parseDatabaseURL(getenv(name))
	if reason != "" {
		return SecretURL{}, fmt.Errorf("invalid configuration: %w", &FieldError{Var: name, Reason: reason})
	}
	return u, nil
}

// LinkOrigin is where links in emails point: the workspace subdomains of BaseDomain (hosted), or
// PublicURL for the single workspace (self-hosting mode). auth.Origins is this type, with the
// behaviour built on it.
type LinkOrigin struct {
	// BaseDomain is the domain workspaces are served under, optionally with a port (hosted mode).
	BaseDomain string
	// SingleWorkspace is the slug of the only workspace (self-hosting mode).
	SingleWorkspace string
	// PublicURL is the origin (scheme://host[:port]) links point to in self-hosting mode, where it is
	// required (checkMode).
	PublicURL string
}

// checkMode states which variables links are built from: exactly one of CRM_BASE_DOMAIN (hosted) and
// CRM_SINGLE_WORKSPACE (self-hosting); CRM_PUBLIC_URL is required with CRM_SINGLE_WORKSPACE and used
// only there (docs/SPEC.md §4.6; decision 2026-12-14 "Configuration: database required, one of base
// domain or single workspace, email to stdout without SMTP"). It takes which of the three are set, so
// an invalid value is reported as invalid, not also as missing.
func checkMode(base, single, public bool) []error {
	switch {
	case !base && !single:
		return []error{ErrNoLinkOrigin}
	case base && single:
		return []error{&FieldError{Var: EnvSingleWorkspace, Reason: "cannot be set together with " + EnvBaseDomain + ": set exactly one (" + EnvBaseDomain + " hosted, " + EnvSingleWorkspace + " self-hosting)"}}
	case single && !public:
		return []error{&FieldError{Var: EnvPublicURL, Reason: "is required with " + EnvSingleWorkspace + " (the origin links in emails point to, e.g. https://crm.example.com)"}}
	case base && public:
		return []error{&FieldError{Var: EnvPublicURL, Reason: "is used only with " + EnvSingleWorkspace + "; hosted, links point to the workspace's subdomain of " + EnvBaseDomain}}
	}
	return nil
}

// ErrNoLinkOrigin is a LinkOrigin that cannot build a link: no base domain, and no single workspace
// with a public URL.
var ErrNoLinkOrigin = &FieldError{Var: EnvBaseDomain, Reason: "is required to build links (or " + EnvSingleWorkspace + " with " + EnvPublicURL + ")"}

// Validate refuses a LinkOrigin that cannot build a link (ErrNoLinkOrigin), for one built in code
// (auth.Origins uses it). One loaded from the environment has passed the stricter checkMode.
func (o LinkOrigin) Validate() error {
	if o.SingleWorkspace != "" {
		if o.PublicURL == "" {
			return ErrNoLinkOrigin // self-hosting links point only to CRM_PUBLIC_URL (task foundation/09)
		}
		return nil
	}
	if o.BaseDomain == "" {
		return ErrNoLinkOrigin
	}
	return nil
}

// LinkOrigin is the configuration's link origin.
func (c *Config) LinkOrigin() LinkOrigin {
	return LinkOrigin{BaseDomain: c.BaseDomain, SingleWorkspace: c.SingleWorkspace, PublicURL: c.PublicURL}
}

// LoadLinkOrigin reads only CRM_BASE_DOMAIN, CRM_SINGLE_WORKSPACE and CRM_PUBLIC_URL, for `crmd admin
// create-workspace`, which prints the owner's set-password link. It applies the same rule as Load
// (loadLinkOrigin, checkMode): CRM_BASE_DOMAIN, or CRM_SINGLE_WORKSPACE with CRM_PUBLIC_URL.
func LoadLinkOrigin(getenv func(string) string) (LinkOrigin, error) {
	o, errs := loadLinkOrigin(getenv)
	if len(errs) > 0 {
		return LinkOrigin{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return o, nil
}

// loadLinkOrigin reads the three variables links are built from, checks each one that is set and
// which of them are set together (checkMode); Load and LoadLinkOrigin both read them through it.
func loadLinkOrigin(getenv func(string) string) (LinkOrigin, []error) {
	o := LinkOrigin{BaseDomain: getenv(EnvBaseDomain), SingleWorkspace: getenv(EnvSingleWorkspace)}
	var errs []error
	if o.BaseDomain != "" && !validHostPort(o.BaseDomain) {
		errs = append(errs, &FieldError{Var: EnvBaseDomain, Reason: fmt.Sprintf("%q is not a lower-case domain name with an optional :port", o.BaseDomain)})
	}
	if o.SingleWorkspace != "" && !ValidSlug(o.SingleWorkspace) {
		errs = append(errs, &FieldError{Var: EnvSingleWorkspace, Reason: fmt.Sprintf("%q is not a workspace slug (lower-case letters, digits and hyphens, 1-63 characters, no leading or trailing hyphen)", o.SingleWorkspace)})
	}
	var reason string
	if o.PublicURL, reason = parseOrigin(getenv(EnvPublicURL)); reason != "" {
		errs = append(errs, &FieldError{Var: EnvPublicURL, Reason: reason})
	}
	errs = append(errs, checkMode(o.BaseDomain != "", o.SingleWorkspace != "", getenv(EnvPublicURL) != "")...)
	return o, errs
}

// parseOrigin reads an http:// or https:// origin: a scheme and a host with an optional port, and
// nothing else (a trailing slash is dropped). Empty is unset.
func parseOrigin(raw string) (origin, reason string) {
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Sprintf("%q is not an http:// or https:// URL with a host", raw)
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Sprintf("%q is not an origin: give only the scheme, host and port (https://crm.example.com)", raw)
	}
	if !validHostPort(u.Host) {
		return "", fmt.Sprintf("%q has a host that is not a lower-case domain name with an optional :port", raw)
	}
	return u.Scheme + "://" + u.Host, ""
}

// String is the configuration with every secret redacted.
func (c Config) String() string {
	var b strings.Builder
	b.WriteString("config{")
	for i, f := range c.fields() {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(f.Key)
		b.WriteByte('=')
		b.WriteString(f.Value.String())
	}
	b.WriteByte('}')
	return b.String()
}

// GoString keeps %#v from printing the secrets.
//
//nolint:gocritic // hugeParam: a value receiver, so a Config value is a fmt.GoStringer too
func (c Config) GoString() string { return c.String() }

// LogValue is the configuration's log form, with every secret redacted.
//
//nolint:gocritic // hugeParam: a value receiver, so a Config value logged with slog is redacted too
func (c Config) LogValue() slog.Value { return slog.GroupValue(c.fields()...) }

func (c *Config) fields() []slog.Attr {
	return []slog.Attr{
		slog.String("http_addr", c.HTTPAddr),
		slog.String("database_url", c.DatabaseURL.String()),
		slog.String("database_owner_url", c.DatabaseOwnerURL.String()),
		slog.String("base_domain", c.BaseDomain),
		slog.String("single_workspace", c.SingleWorkspace),
		slog.String("public_url", c.PublicURL),
		slog.String("smtp_url", c.SMTPURL.String()),
		slog.String("session_key", c.SessionKey.String()),
		slog.String("ingest_key", c.IngestKey.String()),
		slog.Bool("query_tool_off", c.QueryToolOff),
		slog.Bool("oidc_private_issuers", c.OIDCPrivateIssuers),
		slog.String("otlp_endpoint", c.OTLPEndpoint.String()),
	}
}

// SecretURL is a URL that may carry credentials (a password in the user info or in the query). Its
// printed and logged forms show only scheme, user name, host and path.
type SecretURL struct {
	u *url.URL
}

// IsSet reports whether the URL was configured.
func (s SecretURL) IsSet() bool { return s.u != nil }

// Reveal returns the full URL, credentials included. Never log it.
func (s SecretURL) Reveal() string {
	if s.u == nil {
		return ""
	}
	return s.u.String()
}

// String is the URL without its password, query and fragment.
func (s SecretURL) String() string {
	if s.u == nil {
		return ""
	}
	safe := url.URL{Scheme: s.u.Scheme, Host: s.u.Host, Path: s.u.Path}
	if s.u.User != nil {
		if _, hasPassword := s.u.User.Password(); hasPassword {
			safe.User = url.UserPassword(s.u.User.Username(), "xxxxx")
		} else {
			safe.User = url.User(s.u.User.Username())
		}
	}
	out := safe.String()
	if s.u.RawQuery != "" {
		out += "?" + redacted
	}
	return out
}

// GoString keeps %#v from printing the credentials.
func (s SecretURL) GoString() string { return s.String() }

// LogValue is the redacted form.
func (s SecretURL) LogValue() slog.Value { return slog.StringValue(s.String()) }

// SecretKey is a secret key of random bytes from the configuration (the session key, the ingest key).
// Its printed and logged forms never show it.
type SecretKey struct {
	b []byte
}

// SessionKey is the secret key for sessions and CSRF tokens.
type SessionKey = SecretKey

// IsSet reports whether the key was configured.
func (k SecretKey) IsSet() bool { return len(k.b) > 0 }

// Bytes returns the key. Never log it.
func (k SecretKey) Bytes() []byte { return k.b }

// String never shows the key.
func (k SecretKey) String() string {
	if len(k.b) == 0 {
		return ""
	}
	return redacted
}

// GoString keeps %#v from printing the key.
func (k SecretKey) GoString() string { return k.String() }

// LogValue is the redacted form.
func (k SecretKey) LogValue() slog.Value { return slog.StringValue(k.String()) }

// The reasons below never include the value: these variables can hold secrets.
func parseURL(raw string, required bool, schemes ...string) (_ SecretURL, reason string) {
	if raw == "" {
		if required {
			return SecretURL{}, "is required (a " + strings.Join(schemes, " or ") + " URL)"
		}
		return SecretURL{}, ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return SecretURL{}, "is not a valid URL"
	}
	scheme := strings.ToLower(u.Scheme)
	ok := false
	for _, s := range schemes {
		ok = ok || scheme == s
	}
	if !ok {
		return SecretURL{}, "must be a " + strings.Join(schemes, " or ") + " URL"
	}
	if u.Hostname() == "" {
		return SecretURL{}, "must name a host"
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return SecretURL{}, "has an invalid port"
		}
	}
	return SecretURL{u: u}, ""
}

// parseSMTPURL reads CRM_SMTP_URL: an smtp:// or smtps:// URL whose optional `from` query parameter,
// the sender, is one email address on one line (R-4.5.14). It is optional: unset, emails are written
// to stdout instead of sent (docs/SPEC.md §4.6; decision 2026-12-14 "Configuration: database required,
// one of base domain or single workspace, email to stdout without SMTP").
func parseSMTPURL(raw string) (_ SecretURL, reason string) {
	u, reason := parseURL(raw, false, "smtp", "smtps")
	if reason != "" || !u.IsSet() {
		return SecretURL{}, reason
	}
	if from := u.u.Query().Get("from"); from != "" {
		if _, err := mail.ParseAddress(from); err != nil || strings.ContainsAny(from, "\r\n") {
			return SecretURL{}, "has a from parameter that is not one email address (from=CRM%20%3Ccrm%40example.com%3E)"
		}
	}
	return u, ""
}

func parseDatabaseURL(raw string) (_ SecretURL, reason string) {
	u, reason := parseURL(raw, true, "postgres", "postgresql")
	if reason == "" && strings.Trim(u.u.Path, "/") == "" {
		return SecretURL{}, "must name a database (postgres://user:password@host:5432/dbname)"
	}
	return u, reason
}

func parseSessionKey(raw string) (_ SessionKey, reason string) {
	if raw == "" {
		return SessionKey{}, fmt.Sprintf("is required (at least %d random bytes, base64-encoded; e.g. `openssl rand -base64 32`)", MinSessionKeyBytes)
	}
	return parseKey(raw, MinSessionKeyBytes)
}

// parseIngestKey reads CRM_INGEST_KEY: optional, at least MinIngestKeyBytes random bytes in base64 like
// the session key, and never the session key itself, so that signing everyone out (rotating the
// session key) never breaks the products' ingest, and one leaked key is not both
// (docs/assumptions/inbound.md#a6).
func parseIngestKey(raw string, session SessionKey) (_ SecretKey, reason string) {
	if raw == "" {
		return SecretKey{}, ""
	}
	k, reason := parseKey(raw, MinIngestKeyBytes)
	if reason == "" && session.IsSet() && hmac.Equal(k.b, session.b) {
		return SecretKey{}, "must not be the same key as " + EnvSessionKey + " (e.g. `openssl rand -base64 32` for each)"
	}
	return k, reason
}

// parseKey reads a key of at least minBytes random bytes, base64-encoded (standard or URL alphabet,
// padded or not). The reasons never include the value.
func parseKey(raw string, minBytes int) (_ SecretKey, reason string) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil {
			if len(b) < minBytes {
				return SecretKey{}, fmt.Sprintf("is too short: needs at least %d bytes after base64 decoding", minBytes)
			}
			return SecretKey{b: b}, ""
		}
	}
	return SecretKey{}, "is not base64"
}

func checkListenAddr(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Sprintf("%q is not host:port (e.g. :8080)", addr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Sprintf("%q has an invalid port", addr)
	}
	return ""
}

// slugPattern is a workspace slug, and a domain label: lower-case letters, digits and hyphens, 1 to 63
// characters, no leading or trailing hyphen (docs/SPEC.md §4.4; the database checks slugs too).
var slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidSlug reports whether s is a workspace slug. It is the one statement of the rule: the
// configuration, workspace creation and the resolution of a request's host all use it.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) }

func validHostPort(s string) bool {
	host := s
	if h, port, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
		host = h
	}
	if host == "" || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !slugPattern.MatchString(label) {
			return false
		}
	}
	return true
}
