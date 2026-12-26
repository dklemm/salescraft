package oidc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/oauth2"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Where the callback sends the browser (docs/SPEC.md R-4.5.28).
const (
	// SignedInPath is where a sign-in ends: the app.
	SignedInPath = "/"
	// SignInPagePath is where a refused sign-in ends, with ?error=<reason>.
	SignInPagePath = "/login"
	// LinkPagePath is where a link ends: Settings → Sign-in, with ?linked=1 or ?error=<reason>.
	LinkPagePath = "/settings/sign-in"
)

// The scopes a sign-in asks for: the ID token, the email and whether it is verified, the name.
var scopes = []string{gooidc.ScopeOpenID, "email", "profile"}

// Limits of what an ID token brings.
const (
	// MaxSubject is the longest subject an identity has (OpenID Connect Core 1.0 §2: 255 ASCII
	// characters).
	MaxSubject = 255
	// iatSkew is how far the token's iat may be from now, either way: it was issued at the exchange,
	// a moment ago.
	iatSkew = 5 * time.Minute
)

// The expected outcomes of starting a sign-in (POST /v1/auth/oidc/start).
var (
	// ErrNotConfigured: the workspace has no provider.
	ErrNotConfigured = &command.Error{Kind: command.KindNotFound, Code: "oidc_not_configured", Detail: "the workspace has no sign-in provider"}
	// ErrPasswordMode: purpose signin or accept_invite while the workspace signs in with passwords.
	ErrPasswordMode = auth.ErrPasswordMode
	// errSecretUnreadable: the stored client secret does not open under the current key
	// (CRM_SESSION_KEY changed): an admin enters it again.
	errSecretUnreadable = errors.New("oidc: the client secret no longer opens: CRM_SESSION_KEY changed since it was entered")
)

// UnavailableError is a provider that cannot be used now: its discovery document, keys or token
// endpoint cannot be reached, or its client secret no longer opens. A failed dependency, answered 503
// oidc_unavailable and logged once at error.
type UnavailableError struct{ err error }

func (e *UnavailableError) Error() string {
	return "oidc: the provider is unavailable: " + e.err.Error()
}

func (e *UnavailableError) Unwrap() error { return e.err }

// Unavailable is the problem's code (httpapi.Unavailable).
func (*UnavailableError) Unavailable() string { return ReasonUnavailable }

// FlowConfig is what the sign-in flow needs.
type FlowConfig struct {
	Service *Service
	Auth    *auth.Service
	Store   *store.Store
	// Logger reports refusals at info and a provider that cannot be reached at error.
	Logger         *slog.Logger
	TracerProvider trace.TracerProvider
	// MeterProvider counts the sign-ins (crm_oidc_signin_total{result}); none when nil.
	MeterProvider metric.MeterProvider
}

// Flow is signing in with the workspace's provider: the authorization code flow with PKCE (S256),
// state and nonce (docs/SPEC.md R-4.5.24 to R-4.5.30).
type Flow struct {
	svc     *Service
	auth    *auth.Service
	store   *store.Store
	log     *slog.Logger
	layer   *command.Layer
	signIns metric.Int64Counter
}

// NewFlow is the flow; membership.join runs on a command layer of its own, which no adapter exposes.
func NewFlow(cfg *FlowConfig) *Flow {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	mp := cfg.MeterProvider
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	// The instrument's name is a constant: creating it cannot fail, and a no-op one is kept if it did.
	signIns, _ := mp.Meter("github.com/chaordic-io/crm/server/internal/oidc").Int64Counter("crm_oidc_signin_total",
		metric.WithDescription("Callbacks of sign-ins with a workspace's provider, by result: signed_in, joined, linked, or the refusal's reason"))
	opts := []command.LayerOption{command.WithClock(cfg.Service.now)}
	if cfg.TracerProvider != nil {
		opts = append(opts, command.WithTracerProvider(cfg.TracerProvider))
	}
	return &Flow{
		svc: cfg.Service, auth: cfg.Auth, store: cfg.Store, log: logger, signIns: signIns,
		layer: command.NewLayer(cfg.Store, command.MustRegistry(cfg.Service.joinCommand()), opts...),
	}
}

// Started is a sign-in begun: the provider's URL to send the browser to, and the state cookie to set.
type Started struct {
	URL    string
	Cookie *http.Cookie
}

// Start begins a sign-in with the workspace's provider (purpose signin), a link of the signed-in
// person (purpose link; actor is their session's, nil without one: command.ErrUnauthenticated), or the
// acceptance of the invite whose one-time link holds inviteToken (purpose accept_invite, which alone
// takes a token; the state cookie carries it to the callback). It counts against the sign-in limit per
// client address (auth.ErrTooManyAttempts). A workspace without a provider is ErrNotConfigured; purpose
// signin or accept_invite in password mode ErrPasswordMode; a token that is no open invite here the
// refusal of auth.Service.InviteByToken; a provider that cannot be used now an *UnavailableError.
func (f *Flow) Start(ctx context.Context, ws uuid.UUID, purpose, inviteToken string, actor *command.Actor, clientIP string) (Started, error) {
	switch {
	case !knownPurpose(purpose):
		return Started{}, command.Invalid(command.CodeInvalidInput, "purpose is signin, link or accept_invite")
	case purpose == PurposeAcceptInvite && inviteToken == "":
		return Started{}, command.Invalid(command.CodeInvalidInput, "purpose accept_invite needs the inviteToken of the invite's link")
	case purpose != PurposeAcceptInvite && inviteToken != "":
		return Started{}, command.Invalid(command.CodeInvalidInput, "only purpose accept_invite takes an inviteToken")
	}
	if err := f.auth.AllowSignInAttempt(clientIP); err != nil {
		return Started{}, err //nolint:wrapcheck // an expected outcome
	}
	w, p, err := f.load(ctx, ws)
	if err != nil {
		return Started{}, err
	}
	var user uuid.UUID
	switch {
	case purpose != PurposeLink && w.SignInMode != ModeOIDC:
		return Started{}, ErrPasswordMode
	case purpose == PurposeLink && actor == nil:
		return Started{}, command.ErrUnauthenticated
	case purpose == PurposeLink:
		user = actor.ID
	case purpose == PurposeAcceptInvite:
		// Checked here too, so a link that no longer works says so before the provider's sign-in.
		if _, ierr := f.auth.InviteByToken(ctx, ws, inviteToken); ierr != nil {
			return Started{}, ierr //nolint:wrapcheck // an expected outcome, or wrapped by the auth service
		}
	}
	cfg, _, err := f.config(ctx, ws, w.Slug, &p)
	if err != nil {
		return Started{}, err
	}
	st := newFlowState(purpose, p.Issuer, user, f.svc.now())
	st.Invite = inviteToken
	return Started{
		URL:    cfg.AuthCodeURL(st.State, oauth2.S256ChallengeOption(st.Verifier), gooidc.Nonce(st.Nonce)),
		Cookie: stateCookieFor(f.auth.Cookies().Secure, sealState(f.svc.state, ws, &st)),
	}, nil
}

// load is the workspace and its provider; ErrNotConfigured when it has none.
func (f *Flow) load(ctx context.Context, ws uuid.UUID) (db.Workspace, db.OidcProvider, error) {
	var (
		w db.Workspace
		p db.OidcProvider
	)
	err := f.store.ReadTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		if w, err = q.GetWorkspace(ctx, ws); err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		p, err = q.GetOIDCProvider(ctx, ws)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotConfigured
		}
		if err != nil {
			return fmt.Errorf("read the provider: %w", err)
		}
		return nil
	})
	if errors.Is(err, ErrNotConfigured) {
		return db.Workspace{}, db.OidcProvider{}, ErrNotConfigured
	}
	if err != nil {
		return db.Workspace{}, db.OidcProvider{}, fmt.Errorf("oidc: %w", err)
	}
	return w, p, nil
}

// config is the OAuth 2.0 client of the workspace at its provider, from the provider's discovery:
// client_secret_basic with a secret, a public client (PKCE only) without one.
func (f *Flow) config(ctx context.Context, ws uuid.UUID, slug string, p *db.OidcProvider) (*oauth2.Config, *gooidc.Provider, error) {
	gp, err := f.svc.discovery.Provider(ctx, p.Issuer)
	if err != nil {
		return nil, nil, &UnavailableError{err: err}
	}
	var secret string
	if p.ClientSecretSealed != nil {
		plain, err := f.svc.sealer.Open(ws, p.ClientSecretSealed)
		if err != nil {
			return nil, nil, &UnavailableError{err: errSecretUnreadable}
		}
		secret = string(plain)
	}
	endpoint := gp.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	if secret != "" {
		endpoint.AuthStyle = oauth2.AuthStyleInHeader
	}
	return &oauth2.Config{
		ClientID: p.ClientID, ClientSecret: secret, Endpoint: endpoint,
		RedirectURL: f.auth.Origin(slug) + CallbackPath, Scopes: scopes,
	}, gp, nil
}

// Finished is where a callback sends the browser, and the session when someone signed in.
type Finished struct {
	Location string
	SignedIn *auth.SignedIn
}

// outcome is how a callback ended: the result counted, the reason of a refusal, what to log.
type outcome struct {
	purpose  string
	result   string // signed_in, joined, linked, or a Reason
	why      string // a refusal's reason for the log, without personal data
	err      error  // a failure: logged at error (an unreachable provider, a bug)
	signedIn *auth.SignedIn
}

// Callback ends a sign-in or a link: the provider sent the browser back with the query (rawQuery),
// with the state cookie's value. session is the actor of the request's session, if it has one (a link
// needs the session that started it). It never fails: every outcome is a place to send the browser to,
// the app when someone signed in (Finished.SignedIn), SignInPagePath or LinkPagePath with the reason
// otherwise. Refusals are logged at info; a provider that cannot be reached, once at error.
func (f *Flow) Callback(ctx context.Context, ws uuid.UUID, rawQuery, stateValue string, session *command.Actor, clientIP string) Finished {
	o := f.callback(ctx, ws, rawQuery, stateValue, session, clientIP)
	f.signIns.Add(ctx, 1, metric.WithAttributes(attribute.String("result", o.result)))
	switch {
	case o.err != nil:
		f.log.ErrorContext(ctx, "oidc sign-in failed", "purpose", o.purpose, "result", o.result, "error", o.err.Error())
	case o.why != "":
		f.log.InfoContext(ctx, "oidc sign-in refused", "purpose", o.purpose, "reason", o.result, "why", o.why)
	}
	switch {
	case o.purpose == PurposeLink && o.result == resultLinked:
		return Finished{Location: LinkPagePath + "?linked=1"}
	case o.purpose == PurposeLink:
		return Finished{Location: LinkPagePath + "?error=" + url.QueryEscape(o.result)}
	case o.signedIn != nil:
		return Finished{Location: SignedInPath, SignedIn: o.signedIn}
	}
	return Finished{Location: SignInPagePath + "?error=" + url.QueryEscape(o.result)}
}

// The results of a callback that let someone in.
const (
	resultSignedIn = "signed_in"
	resultJoined   = "joined"
	resultLinked   = "linked"
)

func refused(purpose, reason, why string) outcome {
	return outcome{purpose: purpose, result: reason, why: why}
}

func (f *Flow) callback(ctx context.Context, ws uuid.UUID, rawQuery, stateValue string, session *command.Actor, clientIP string) outcome {
	// The state first, so a throttled link goes back to the link page; every callback counts.
	st, stateErr := openState(f.svc.state, ws, stateValue, f.svc.now())
	purpose := PurposeSignIn
	if stateErr == nil {
		purpose = st.Purpose
	}
	if err := f.auth.AllowSignInAttempt(clientIP); err != nil {
		return refused(purpose, auth.ErrTooManyAttempts.Code, "too many sign-in attempts from the address")
	}
	if stateErr != nil {
		return refused(PurposeSignIn, ReasonFailed, "the state cookie is missing, does not open or has expired")
	}
	params, err := parseCallback(rawQuery)
	switch {
	case err != nil:
		return refused(st.Purpose, ReasonFailed, "the callback's query is malformed")
	case !sameState(params.State, st.State):
		return refused(st.Purpose, ReasonFailed, "the state does not match the cookie's")
	case params.Error != "":
		return refused(st.Purpose, ReasonFailed, "the provider answered "+errorCode(params.Error))
	case st.Purpose == PurposeLink && (session == nil || session.ID != st.User):
		return refused(st.Purpose, ReasonFailed, "the link's session ended or changed")
	}
	w, p, err := f.load(ctx, ws)
	switch {
	case errors.Is(err, ErrNotConfigured):
		return refused(st.Purpose, ReasonFailed, "the workspace has no provider any more")
	case err != nil:
		return outcome{purpose: st.Purpose, result: ReasonFailed, err: err}
	case p.Issuer != st.Issuer:
		return refused(st.Purpose, ReasonFailed, "the provider changed since the sign-in started")
	case params.Iss != "" && params.Iss != p.Issuer:
		return refused(st.Purpose, ReasonFailed, "the callback names another issuer (RFC 9207)")
	}
	claims, err := f.exchange(ctx, ws, &w, &p, &st, params.Code)
	if unavailable, ok := errors.AsType[*UnavailableError](err); ok {
		return outcome{purpose: st.Purpose, result: ReasonUnavailable, err: unavailable}
	}
	if err != nil {
		return refused(st.Purpose, ReasonFailed, err.Error())
	}
	facts, err := f.facts(ctx, ws, &w, &p, &claims, &st, session)
	if err != nil {
		return outcome{purpose: st.Purpose, result: ReasonFailed, err: err}
	}
	d := Decide(&facts)
	return f.apply(ctx, ws, &p, &st, &claims, session, &d)
}

// errorCode is the provider's error code (OAuth 2.0's error parameter), kept to what such codes are
// made of, for the log.
func errorCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || (r >= 'a' && r <= 'z') {
			return r
		}
		return -1
	}, s)
}

// exchange trades the code for the tokens, with the PKCE verifier, and verifies the ID token with
// go-oidc: its signature by the provider's keys, its issuer, audience, authorised party, expiry, issue
// time and the nonce. An error is an *UnavailableError when the provider could not be reached, else a
// token or answer that is not valid (its text says why, without the token).
func (f *Flow) exchange(ctx context.Context, ws uuid.UUID, w *db.Workspace, p *db.OidcProvider, st *flowState, code string) (Claims, error) {
	cfg, gp, err := f.config(ctx, ws, w.Slug, p)
	if err != nil {
		return Claims{}, err
	}
	raw, err := f.tokens(ctx, cfg, st, code)
	if err != nil {
		return Claims{}, err
	}
	return f.verify(ctx, p, gp, st, raw)
}

// tokens is the code exchange (a span, oidc.exchange): the raw ID token.
func (f *Flow) tokens(ctx context.Context, cfg *oauth2.Config, st *flowState, code string) (string, error) {
	ctx, span := f.svc.tracer.Start(ctx, "oidc.exchange")
	defer span.End()
	// The fetcher's client bounds the exchange as it bounds every read of the provider (publicfetch.Timeout).
	tok, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, f.svc.discovery.client), code, oauth2.VerifierOption(st.Verifier))
	refusal, rejected := errors.AsType[*oauth2.RetrieveError](err)
	// A 5xx is a provider that is down, not one that refused the code (R-4.5.25).
	if rejected && refusal.Response != nil && refusal.Response.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, "unreachable")
		return "", &UnavailableError{err: fmt.Errorf("exchange the code: the token endpoint answered %d", refusal.Response.StatusCode)}
	}
	if rejected {
		span.SetStatus(codes.Error, "refused")
		return "", fmt.Errorf("the provider refused the code (%s)", errorCode(refusal.ErrorCode))
	}
	if err != nil {
		span.SetStatus(codes.Error, "unreachable")
		return "", &UnavailableError{err: fmt.Errorf("exchange the code: %w", err)}
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		span.SetStatus(codes.Error, "no ID token")
		return "", errors.New("the provider's answer has no ID token")
	}
	return raw, nil
}

// tokenClaims are the claims read from a verified ID token besides go-oidc's.
type tokenClaims struct {
	Email string `json:"email"`
	// EmailVerified and EmailDomainOwnerVerified (Microsoft Entra ID's xms_edov) stay raw, so an absent
	// claim (nil) is told apart from any value it holds, null included.
	EmailVerified            json.RawMessage `json:"email_verified"`
	EmailDomainOwnerVerified json.RawMessage `json:"xms_edov"`
	Name                     string          `json:"name"`
	GivenName                string          `json:"given_name"`
	FamilyName               string          `json:"family_name"`
	AZP                      string          `json:"azp"`
}

// emailVerified is whether the token vouches for its email (R-4.5.25): email_verified is true, or the
// token has no email_verified and Entra ID's xms_edov is true
// (docs/decisions/2026-12-22-an-id-token-without-email-verified-counts-its-email-as-verif.md). An
// email_verified that is there and not true wins over xms_edov.
func (tc *tokenClaims) emailVerified() bool {
	if tc.EmailVerified != nil {
		return claimTrue(tc.EmailVerified)
	}
	return claimTrue(tc.EmailDomainOwnerVerified)
}

// claimTrue is whether a boolean claim is true or the string "true" (docs/assumptions/auth.md#a11).
func claimTrue(raw json.RawMessage) bool {
	var v any
	if raw == nil || json.Unmarshal(raw, &v) != nil {
		return false
	}
	return v == true || v == "true"
}

// verify checks the ID token (a span, oidc.verify) and answers its claims.
func (f *Flow) verify(ctx context.Context, p *db.OidcProvider, gp *gooidc.Provider, st *flowState, raw string) (Claims, error) {
	ctx, span := f.svc.tracer.Start(ctx, "oidc.verify")
	defer span.End()
	return f.svc.verifyToken(ctx, gp, p.Issuer, p.ClientID, st.Nonce, raw)
}

// verifyToken checks the raw ID token of the provider gp (at issuer) for the client and the nonce, and
// answers its claims; it sets the status of the context's span when it fails.
func (s *Service) verifyToken(ctx context.Context, gp *gooidc.Provider, issuer, clientID, nonce, raw string) (Claims, error) {
	span := trace.SpanFromContext(ctx)
	var meta struct {
		JWKSURI    string   `json:"jwks_uri"`
		Algorithms []string `json:"id_token_signing_alg_values_supported"`
	}
	if err := gp.Claims(&meta); err != nil || meta.JWKSURI == "" {
		span.SetStatus(codes.Error, "no keys")
		return Claims{}, &UnavailableError{err: errors.New("the provider's discovery document names no keys")}
	}
	keys := s.keys.set(meta.JWKSURI)
	if err := keys.prepare(ctx, raw); err != nil {
		span.SetStatus(codes.Error, "keys unreachable")
		return Claims{}, &UnavailableError{err: err}
	}
	algs := slices.DeleteFunc(slices.Clone(meta.Algorithms), func(a string) bool { return !supportedAlgorithm(a) })
	verifier := gooidc.NewVerifier(issuer, keys, &gooidc.Config{ClientID: clientID, SupportedSigningAlgs: algs, Now: s.now})
	tok, err := verifier.Verify(ctx, raw)
	if err != nil {
		span.SetStatus(codes.Error, "invalid")
		return Claims{}, fmt.Errorf("the ID token is not valid: %w", err)
	}
	c, err := checkToken(tok, clientID, nonce, s.now())
	if err != nil {
		span.SetStatus(codes.Error, "invalid")
		return Claims{}, err
	}
	return c, nil
}

// checkToken checks what go-oidc leaves to its caller (OpenID Connect Core 1.0 §3.1.3.7): the nonce, the
// authorised party (azp, required when there are several audiences), the issue time; then reads the
// claims.
func checkToken(tok *gooidc.IDToken, clientID, nonce string, now time.Time) (Claims, error) {
	var tc tokenClaims
	if err := tok.Claims(&tc); err != nil {
		return Claims{}, fmt.Errorf("the ID token's claims are malformed: %w", err)
	}
	switch {
	case subtle.ConstantTimeCompare([]byte(tok.Nonce), []byte(nonce)) != 1:
		return Claims{}, errors.New("the ID token's nonce is not the sign-in's")
	case len(tok.Audience) > 1 && tc.AZP == "", tc.AZP != "" && tc.AZP != clientID:
		return Claims{}, errors.New("the ID token's authorised party is not this client")
	case tok.IssuedAt.IsZero() || tok.IssuedAt.After(now.Add(iatSkew)) || tok.IssuedAt.Before(now.Add(-iatSkew-StateLifetime)):
		return Claims{}, errors.New("the ID token's issue time is missing or too far from now")
	case tok.Subject == "" || len(tok.Subject) > MaxSubject || !utf8.ValidString(tok.Subject):
		return Claims{}, errors.New("the ID token's subject is empty or too long")
	}
	return Claims{
		Subject: tok.Subject, Email: strings.ToLower(strings.TrimSpace(tc.Email)),
		EmailVerified: tc.emailVerified(), Name: personName(&tc),
	}, nil
}

// personName is the person's name from the token: name, or given_name and family_name; control
// characters become spaces, surrounding spaces go, and it is cut to workspace.MaxUserName characters.
func personName(tc *tokenClaims) string {
	name := tc.Name
	if strings.TrimSpace(name) == "" {
		name = tc.GivenName + " " + tc.FamilyName
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(name, "")))
	if r := []rune(name); len(r) > workspace.MaxUserName {
		name = strings.TrimSpace(string(r[:workspace.MaxUserName]))
	}
	return name
}

// facts reads what the decision needs about the person the provider vouched for.
func (f *Flow) facts(ctx context.Context, ws uuid.UUID, w *db.Workspace, p *db.OidcProvider, c *Claims, st *flowState, session *command.Actor) (Facts, error) {
	facts := Facts{Purpose: st.Purpose, Mode: w.SignInMode, Claims: *c, AllowedDomains: p.AllowedDomains}
	err := f.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		if facts.IdentityUser, err = optional(q.GetIdentityUser(ctx, db.GetIdentityUserParams{Issuer: p.Issuer, Subject: c.Subject})); err != nil {
			return fmt.Errorf("read the identity: %w", err)
		}
		if workspace.ValidEmail(c.Email) {
			u, uerr := q.GetUserByEmail(ctx, c.Email)
			switch {
			case uerr == nil:
				facts.EmailUser = u.ID
			case !errors.Is(uerr, pgx.ErrNoRows):
				return fmt.Errorf("read the email's user: %w", uerr)
			}
		}
		if facts.EmailUserLinked, err = linkedElsewhere(ctx, q, facts.EmailUser, p.Issuer, c.Subject); err != nil {
			return err
		}
		if session != nil {
			facts.SignedIn = session.ID
			if facts.SignedInLinked, err = linkedElsewhere(ctx, q, session.ID, p.Issuer, c.Subject); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Facts{}, fmt.Errorf("oidc: %w", err)
	}
	err = f.store.ReadTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var rerr error
		if facts.IdentityUserMember, rerr = member(ctx, q, ws, facts.IdentityUser); rerr != nil {
			return rerr
		}
		if facts.EmailUserMember, rerr = member(ctx, q, ws, facts.EmailUser); rerr != nil {
			return rerr
		}
		facts.Blocked, rerr = blocked(ctx, q, ws, &facts)
		return rerr
	})
	if err != nil {
		return Facts{}, fmt.Errorf("oidc: %w", err)
	}
	if st.Purpose == PurposeAcceptInvite {
		if err := f.inviteFacts(ctx, ws, p.Issuer, c.Subject, st.Invite, &facts); err != nil {
			return Facts{}, err
		}
	}
	return facts, nil
}

// inviteFacts reads, for purpose accept_invite, whether the token is an open invite of the workspace
// and, when it is, who it invites: the user with its email, whether they are a member and whether they
// are linked to another identity at the issuer.
func (f *Flow) inviteFacts(ctx context.Context, ws uuid.UUID, issuer, subject, token string, facts *Facts) error {
	inv, err := f.auth.InviteByToken(ctx, ws, token)
	if refusal, ok := errors.AsType[*command.Error](err); ok {
		facts.InviteRefusal = refusal.Code
		return nil
	}
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	err = f.store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		u, uerr := q.GetUserByEmail(ctx, inv.Email)
		switch {
		case errors.Is(uerr, pgx.ErrNoRows):
			return nil
		case uerr != nil:
			return fmt.Errorf("read the invite's user: %w", uerr)
		}
		facts.InviteUser = u.ID
		facts.InviteUserLinked, uerr = linkedElsewhere(ctx, q, u.ID, issuer, subject)
		return uerr
	})
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	err = f.store.ReadTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var merr error
		facts.InviteUserMember, merr = member(ctx, q, ws, facts.InviteUser)
		return merr
	})
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	return nil
}

// optional is the id a query found, uuid.Nil when it found none.
func optional(id uuid.UUID, err error) (uuid.UUID, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return id, err
}

// linkedElsewhere reports whether the user is linked to an identity at the issuer other than subject.
func linkedElsewhere(ctx context.Context, q *db.Queries, user uuid.UUID, issuer, subject string) (bool, error) {
	if user == uuid.Nil {
		return false, nil
	}
	sub, err := q.GetUserIdentityAtIssuer(ctx, db.GetUserIdentityAtIssuerParams{UserID: user, Issuer: issuer})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the user's identity: %w", err)
	}
	return sub != subject, nil
}

// blocked reports whether the person a sign-in would let in is blocked in the workspace: the user of
// the identity, else the user with the email (R-4.5.34). A link is never refused as blocked: the person
// linking is a member, and a member is never blocked.
func blocked(ctx context.Context, q *db.Queries, ws uuid.UUID, f *Facts) (bool, error) {
	user := f.IdentityUser
	if user == uuid.Nil {
		user = f.EmailUser
	}
	if f.Purpose != PurposeSignIn || user == uuid.Nil {
		return false, nil
	}
	b, err := q.IsBlocked(ctx, db.IsBlockedParams{WorkspaceID: ws, UserID: user})
	if err != nil {
		return false, fmt.Errorf("read the block: %w", err)
	}
	return b, nil
}

// member reports whether the user is a member of the workspace.
func member(ctx context.Context, q *db.Queries, ws, user uuid.UUID) (bool, error) {
	if user == uuid.Nil {
		return false, nil
	}
	_, err := q.GetMembershipByUser(ctx, db.GetMembershipByUserParams{WorkspaceID: ws, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the membership: %w", err)
	}
	return true, nil
}

// apply carries the decision out: membership.join for someone who joins, then session.create (with
// the identity linked when it is not yet), user_identity.link for a link, or invite.accept with the
// provider for someone who accepts an invite.
func (f *Flow) apply(ctx context.Context, ws uuid.UUID, p *db.OidcProvider, st *flowState, c *Claims, session *command.Actor, d *Decision) outcome {
	switch d.Action {
	case Refuse:
		return refused(st.Purpose, d.Reason, d.Why)
	case Link:
		if d.LinkIdentity {
			if err := f.auth.LinkIdentity(ctx, session, p.Issuer, c.Subject); err != nil {
				return f.commandFailed(st.Purpose, err)
			}
		}
		return outcome{purpose: st.Purpose, result: resultLinked}
	case Join:
		user, err := f.joinWorkspace(ctx, ws, c, d)
		if err != nil {
			return f.commandFailed(st.Purpose, err)
		}
		return f.signIn(ctx, ws, p, st, c, user, d.LinkIdentity, resultJoined)
	case SignIn:
		return f.signIn(ctx, ws, p, st, c, d.User, d.LinkIdentity, resultSignedIn)
	case AcceptInvite:
		signed, err := f.auth.AcceptInviteWithProvider(ctx, ws, st.Invite, p.Issuer, c.Subject, c.Name)
		if err != nil {
			return f.commandFailed(st.Purpose, err)
		}
		return outcome{purpose: st.Purpose, result: resultJoined, signedIn: &signed}
	}
	return outcome{purpose: st.Purpose, result: ReasonFailed, err: fmt.Errorf("oidc: unknown action %d", d.Action)}
}

func (f *Flow) signIn(ctx context.Context, ws uuid.UUID, p *db.OidcProvider, st *flowState, c *Claims, user uuid.UUID, link bool, result string) outcome {
	signed, err := f.auth.SignInWithProvider(ctx, ws, user, p.Issuer, c.Subject, link)
	if err != nil {
		return f.commandFailed(st.Purpose, err)
	}
	return outcome{purpose: st.Purpose, result: result, signedIn: &signed}
}

// joinWorkspace runs membership.join as crmd itself for the decision's user (a new one when uuid.Nil)
// and answers who joined. Someone who became a member meanwhile (a second tab) simply signs in.
func (f *Flow) joinWorkspace(ctx context.Context, ws uuid.UUID, c *Claims, d *Decision) (uuid.UUID, error) {
	in := joinInput{UserID: d.User, Email: c.Email, Name: c.Name}
	if d.User == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, fmt.Errorf("oidc: user id: %w", err)
		}
		in.UserID, in.NewUser = id, true
	}
	_, err := f.layer.Run(ctx, &command.Actor{Kind: command.ActorSystem, Workspace: ws}, "membership.join", in, command.Options{})
	if errors.Is(err, workspace.ErrAlreadyMember) {
		return in.UserID, nil
	}
	if err != nil {
		return uuid.Nil, err //nolint:wrapcheck // the layer's errors carry the command's name already
	}
	return in.UserID, nil
}

// acceptInviteCodes are the expected outcomes of invite.accept with the provider that the sign-in page
// is sent with as they are (R-4.5.28): the invite is gone meanwhile, or the identity or the invitee
// was linked, or the invitee joined, meanwhile.
var acceptInviteCodes = []string{
	auth.ErrInviteNotFound.Code, auth.ErrInviteAccepted.Code, auth.ErrInviteRevoked.Code, auth.ErrInviteExpired.Code,
	auth.ErrIdentityTaken.Code, auth.ErrAlreadyLinked.Code, workspace.ErrAlreadyMember.Code, ReasonPasswordMode,
}

// commandFailed is the outcome of a command that did not run: its expected outcome as the reason (an
// identity linked meanwhile, a conflict), anything else a failure logged at error. A sign-in uses only
// the codes the sign-in page knows (R-4.5.28): a link that raced another one is oidc_failed, or
// oidc_not_allowed when the person got another identity at the provider, as Decide says; oidc_blocked
// when they were removed meanwhile (ErrJoinBlocked). An invite accepted with the provider keeps
// invite.accept's own codes (acceptInviteCodes).
func (*Flow) commandFailed(purpose string, err error) outcome {
	if expected, ok := errors.AsType[*command.Error](err); ok && purpose == PurposeAcceptInvite && slices.Contains(acceptInviteCodes, expected.Code) {
		return refused(purpose, expected.Code, "invite.accept refused: "+expected.Code)
	}
	switch {
	case errors.Is(err, auth.ErrIdentityTaken) && purpose == PurposeLink:
		return refused(purpose, ReasonIdentityTaken, "the identity is linked to someone else")
	case errors.Is(err, auth.ErrIdentityTaken):
		return refused(purpose, ReasonFailed, "the identity was linked to someone else meanwhile")
	case errors.Is(err, auth.ErrAlreadyLinked) && purpose == PurposeLink:
		return refused(purpose, ReasonAlreadyLinked, "the person is linked to another identity at this provider")
	case errors.Is(err, auth.ErrAlreadyLinked):
		return refused(purpose, ReasonNotAllowed, "the email's user was linked to another identity at this provider meanwhile")
	case errors.Is(err, ErrJoinBlocked):
		return refused(purpose, ReasonBlocked, "the person was removed from the workspace meanwhile")
	}
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return refused(purpose, ReasonFailed, "the sign-in's command was refused: "+expected.Code)
	}
	return outcome{purpose: purpose, result: ReasonFailed, err: err}
}
