package oidc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Limits of a provider's settings (the checks of migration 00031 hold the same).
const (
	MaxDisplayName    = 60
	MaxIssuer         = 2048
	MaxClientID       = 255
	MaxClientSecret   = 512
	MaxAllowedDomains = 50
)

// The expected outcomes of the provider's commands (docs/SPEC.md §5.3).
var (
	// ErrIssuerMismatchRefusal: the discovery document's issuer is not the one given.
	ErrIssuerMismatchRefusal = command.Invalid("oidc_issuer_mismatch", "the provider's discovery document names another issuer")
	// ErrIssuerUnreachableRefusal: the discovery document could not be read, or is on an address crmd may
	// not reach.
	ErrIssuerUnreachableRefusal = command.Invalid("oidc_issuer_unreachable", "the provider's discovery document could not be read")
	// ErrSignInModeOIDC: the workspace signs in with this provider, so the change could lock everyone out.
	ErrSignInModeOIDC = &command.Error{
		Kind: command.KindConflict, Code: "sign_in_mode_oidc",
		Detail: "the workspace signs in with this provider: switch it to passwords first",
	}
	// ErrProviderNotFound: the workspace has no provider.
	ErrProviderNotFound = command.NotFound("oidc_provider_not_found", "the workspace has no sign-in provider")
)

// SignInProvider is a workspace's OpenID Connect provider as the API shows it: never its client secret.
type SignInProvider struct {
	DisplayName     string   `json:"displayName" doc:"The name on the sign-in button: Sign in with <displayName>"`
	Issuer          string   `json:"issuer" doc:"The provider's issuer URL, exactly as its discovery document names it"`
	ClientID        string   `json:"clientId"`
	HasClientSecret bool     `json:"hasClientSecret" doc:"Whether a client secret is stored (never shown)"`
	SecretReadable  bool     `json:"secretReadable" doc:"Whether the stored client secret opens under the server's current key: false without one, and after CRM_SESSION_KEY was changed, until it is entered again"`
	AllowedDomains  []string `json:"allowedDomains" nullable:"false" doc:"The email domains people may sign in with, lower case; empty: every domain the provider lets in"`
	// NewcomerAccess is the line access of people who join on their first sign-in.
	NewcomerAccess workspace.Access `json:"newcomerAccess" doc:"The business lines of people who join on their first sign-in: all lines, or the chosen ones (none when empty)"`
	Version        int64            `json:"version"`
	CreatedAt      time.Time        `json:"createdAt"`
}

// providerFrom is the row as the API shows it; whether its secret opens is checked with the sealer.
func (s *Service) providerFrom(p *db.OidcProvider) SignInProvider {
	readable := false
	if p.ClientSecretSealed != nil {
		_, err := s.sealer.Open(p.WorkspaceID, p.ClientSecretSealed)
		readable = err == nil
	}
	lines := p.NewcomerLines
	if lines == nil || p.NewcomerAllLines {
		lines = []uuid.UUID{}
	}
	domains := p.AllowedDomains
	if domains == nil {
		domains = []string{}
	}
	return SignInProvider{
		DisplayName: p.DisplayName, Issuer: p.Issuer, ClientID: p.ClientID,
		HasClientSecret: p.ClientSecretSealed != nil, SecretReadable: readable, AllowedDomains: domains,
		NewcomerAccess: workspace.Access{AllLines: p.NewcomerAllLines, BusinessLines: lines},
		Version:        p.Version, CreatedAt: p.CreatedAt,
	}
}

// SetProviderInput is the input of oidc_provider.set: the whole provider.
type SetProviderInput struct {
	DisplayName string `json:"displayName" minLength:"1" maxLength:"60" doc:"The name on the sign-in button; surrounding spaces are dropped."`
	Issuer      string `json:"issuer" minLength:"1" maxLength:"2048" doc:"The provider's issuer URL (https), exactly as its discovery document (<issuer>/.well-known/openid-configuration) names it."`
	ClientID    string `json:"clientId" minLength:"1" maxLength:"255" doc:"The client id the provider gave this workspace."`
	// ClientSecret is never written to the event.
	ClientSecret   *string        `json:"clientSecret,omitempty" maxLength:"512" doc:"The client secret the provider gave, if any. Absent: the stored one is kept; \"\" clears it (a public client, with PKCE only)."`
	AllowedDomains []string       `json:"allowedDomains,omitempty" maxItems:"50" doc:"The email domains people may sign in with (example.com), stored lower case; absent or empty: every domain the provider lets in."`
	NewcomerAccess NewcomerAccess `json:"newcomerAccess,omitempty" doc:"The business lines of people who join on their first sign-in: allLines, or the chosen businessLines (none when empty, the default)."`
}

// NewcomerAccess is the business lines people get who join on their first sign-in: all lines, or the
// chosen ones, none when empty.
type NewcomerAccess struct {
	AllLines      bool        `json:"allLines,omitempty" doc:"Every business line, including lines created later"`
	BusinessLines []uuid.UUID `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines, when allLines is false; none when empty"`
}

// Validate refuses what the provider's rules never accept: a blank or long name, an issuer that is no
// https URL, a client id or secret with control characters, an email domain that is none, and line
// access that is both all lines and a chosen set.
func (in SetProviderInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if err := command.CheckLine("the display name", in.DisplayName, MaxDisplayName); err != nil {
		return fmt.Errorf("check the display name: %w", err)
	}
	if why := CheckIssuer(strings.TrimSpace(in.Issuer)); why != "" {
		return command.Invalid(command.CodeInvalidInput, why)
	}
	if err := command.CheckLine("the client id", in.ClientID, MaxClientID); err != nil {
		return fmt.Errorf("check the client id: %w", err)
	}
	if in.ClientSecret != nil && (utf8.RuneCountInString(*in.ClientSecret) > MaxClientSecret || !utf8.ValidString(*in.ClientSecret) ||
		strings.ContainsFunc(*in.ClientSecret, func(r rune) bool { return r < 0x20 || r == 0x7f })) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the client secret is longer than %d characters or holds control characters", MaxClientSecret))
	}
	if _, err := normaliseDomains(in.AllowedDomains); err != nil {
		return err
	}
	a := in.NewcomerAccess
	switch {
	case a.AllLines && len(a.BusinessLines) > 0:
		return command.Invalid(command.CodeInvalidInput, "give newcomers either allLines or businessLines, not both")
	case len(a.BusinessLines) > workspace.MaxChosenLines:
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("choose at most %d business lines for newcomers", workspace.MaxChosenLines))
	case slices.Contains(a.BusinessLines, uuid.Nil):
		return command.Invalid(command.CodeInvalidInput, "a business line id is missing")
	}
	return nil
}

// BusinessLines are the lines newcomers get: the actor must have access to each.
func (in SetProviderInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return in.NewcomerAccess.BusinessLines
}

// EventArguments keeps the client secret out of the event: it records only whether the secret was
// kept, set or cleared.
func (in SetProviderInput) EventArguments() any { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	change := "kept"
	switch {
	case in.ClientSecret != nil && *in.ClientSecret == "":
		change = "cleared"
	case in.ClientSecret != nil:
		change = "set"
	}
	return struct {
		DisplayName    string         `json:"displayName"`
		Issuer         string         `json:"issuer"`
		ClientID       string         `json:"clientId"`
		ClientSecret   string         `json:"clientSecret"`
		AllowedDomains []string       `json:"allowedDomains"`
		NewcomerAccess NewcomerAccess `json:"newcomerAccess"`
	}{in.DisplayName, in.Issuer, in.ClientID, change, in.AllowedDomains, in.NewcomerAccess}
}

// CheckIssuer reports why an issuer is no URL a provider may have, or "": https, a host, no user
// information, query or fragment, no spaces, at most MaxIssuer bytes.
func CheckIssuer(issuer string) string {
	switch {
	case len(issuer) > MaxIssuer:
		return fmt.Sprintf("the issuer is longer than %d characters", MaxIssuer)
	case !strings.HasPrefix(issuer, "https://"):
		return "the issuer is no https URL"
	case strings.ContainsAny(issuer, "?#") || strings.ContainsFunc(issuer, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return "the issuer URL has a query, a fragment, spaces or control characters"
	case !utf8.ValidString(issuer):
		return "the issuer URL is not UTF-8"
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(issuer, "https://"), "/")
	if host == "" || strings.Contains(host, "@") {
		return "the issuer URL has no host, or user information"
	}
	return ""
}

// normaliseDomains is the allowed email domains as they are stored: each lower case, an
// internationalised one as its A-label (contact.NormaliseDomain), sorted, without duplicates.
func normaliseDomains(domains []string) ([]string, error) {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		n, err := contact.NormaliseDomain(d)
		if err != nil || strings.ContainsAny(d, "/:@") {
			return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%q is not an email domain (example.com)", d))
		}
		out = append(out, n)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > MaxAllowedDomains {
		return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("allow at most %d email domains", MaxAllowedDomains))
	}
	return out, nil
}

// RemoveProviderInput is the input of oidc_provider.remove.
type RemoveProviderInput struct{}

// RemoveProviderOutput is what oidc_provider.remove returns: the provider as it was.
type RemoveProviderOutput struct {
	Removed SignInProvider `json:"removed"`
}

// Commands are the provider's commands. s may be nil where only their definitions are needed (the
// OpenAPI document, the demo seeder); running one then fails.
func Commands(s *Service) []command.Command {
	return []command.Command{
		command.Define(command.Info{
			Name: "oidc_provider.set", Permission: command.PermMembers,
			Summary: "Set the sign-in provider",
			Description: "Sets the workspace's OpenID Connect provider (owners and admins). Before saving, the provider's discovery document is read: " +
				"422 oidc_issuer_mismatch when it names another issuer, 422 oidc_issuer_unreachable when it cannot be read or is on an address this server does not reach (public addresses only, unless the operator sets CRM_OIDC_PRIVATE_ISSUERS=on; never link-local, multicast or reserved). " +
				"While the workspace signs in with the provider, its issuer and client id cannot change (409 sign_in_mode_oidc). " +
				"Newcomers' business lines must be the workspace's (404 business_line_not_found). The client secret is stored sealed and never shown or recorded.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in SetProviderInput) (SignInProvider, []command.EntityRef, error) {
			return s.set(ctx, tx, actor, &in)
		}),
		command.Define(command.Info{
			Name: "oidc_provider.remove", Permission: command.PermMembers,
			Summary: "Remove the sign-in provider",
			Description: "Removes the workspace's OpenID Connect provider (owners and admins); refused while the workspace signs in with it (409 sign_in_mode_oidc). " +
				"404 oidc_provider_not_found when the workspace has none.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, _ RemoveProviderInput) (RemoveProviderOutput, []command.EntityRef, error) {
			return s.remove(ctx, tx, actor)
		}),
	}
}

var errNoService = errors.New("oidc: the provider's commands run without the service")

func (s *Service) set(ctx context.Context, tx command.Tx, actor *command.Actor, in *SetProviderInput) (SignInProvider, []command.EntityRef, error) {
	if s == nil {
		return SignInProvider{}, nil, errNoService
	}
	issuer, clientID := strings.TrimSpace(in.Issuer), strings.TrimSpace(in.ClientID)
	domains, err := normaliseDomains(in.AllowedDomains)
	if err != nil {
		return SignInProvider{}, nil, err
	}
	// The document is read before any lock is taken: the fetch may take up to publicfetch.Timeout.
	if cerr := s.checkIssuer(ctx, issuer); cerr != nil {
		return SignInProvider{}, nil, cerr
	}
	w, err := tx.Q.LockWorkspace(ctx, actor.Workspace)
	if err != nil {
		return SignInProvider{}, nil, fmt.Errorf("read the workspace: %w", err)
	}
	old, found, err := lockProvider(ctx, tx, actor.Workspace)
	if err != nil {
		return SignInProvider{}, nil, err
	}
	if err = tx.CheckExpectedVersion(old.Version); err != nil {
		return SignInProvider{}, nil, fmt.Errorf("oidc provider: %w", err)
	}
	if found && w.SignInMode == ModeOIDC && (issuer != old.Issuer || clientID != old.ClientID) {
		return SignInProvider{}, nil, ErrSignInModeOIDC.WithDetail("the workspace signs in with this provider, so its issuer and client id cannot change: switch it to passwords first")
	}
	lines := []uuid.UUID{}
	if !in.NewcomerAccess.AllLines {
		if lines, err = workspace.ChosenLines(ctx, tx, actor.Workspace, in.NewcomerAccess.BusinessLines); err != nil {
			return SignInProvider{}, nil, err //nolint:wrapcheck // an expected outcome (*command.Error) or wrapped already
		}
	}
	sealed := old.ClientSecretSealed
	if in.ClientSecret != nil {
		sealed = nil
		if *in.ClientSecret != "" {
			sealed = s.sealer.Seal(actor.Workspace, []byte(*in.ClientSecret))
		}
	}
	var p db.OidcProvider
	if found {
		p, err = tx.Q.UpdateOIDCProvider(ctx, db.UpdateOIDCProviderParams{
			WorkspaceID: actor.Workspace, DisplayName: strings.TrimSpace(in.DisplayName), Issuer: issuer, ClientID: clientID,
			ClientSecretSealed: sealed, AllowedDomains: domains, NewcomerAllLines: in.NewcomerAccess.AllLines, NewcomerLines: lines,
		})
	} else {
		p, err = tx.Q.InsertOIDCProvider(ctx, db.InsertOIDCProviderParams{
			WorkspaceID: actor.Workspace, DisplayName: strings.TrimSpace(in.DisplayName), Issuer: issuer, ClientID: clientID,
			ClientSecretSealed: sealed, AllowedDomains: domains, NewcomerAllLines: in.NewcomerAccess.AllLines, NewcomerLines: lines,
		})
	}
	if err != nil {
		return SignInProvider{}, nil, fmt.Errorf("store the provider: %w", err)
	}
	return s.providerFrom(&p), []command.EntityRef{{Type: "oidc_provider", ID: actor.Workspace}}, nil
}

// checkIssuer reads the issuer's discovery document: it must be readable, on an address crmd may
// reach, and name exactly this issuer.
func (s *Service) checkIssuer(ctx context.Context, issuer string) error {
	_, err := s.discovery.Provider(ctx, issuer)
	if mismatch, ok := errors.AsType[*MismatchError](err); ok {
		return ErrIssuerMismatchRefusal.WithDetail(fmt.Sprintf("the discovery document of %s names the issuer %q: give exactly that", issuer, cut(mismatch.Discovered, 200)))
	}
	if errors.Is(err, publicfetch.ErrPrivateAddress) && s.privateIssuers {
		return ErrIssuerUnreachableRefusal.WithDetail(issuer + " is on an address this server never reaches (link-local, multicast or reserved)")
	}
	if errors.Is(err, publicfetch.ErrPrivateAddress) {
		return ErrIssuerUnreachableRefusal.WithDetail(issuer + " is not on a public address, and this server reaches providers on public addresses only")
	}
	if err != nil {
		return ErrIssuerUnreachableRefusal.WithDetail("could not read the discovery document " + strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration")
	}
	return nil
}

// cut is s cut to at most n characters.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// lockProvider is the workspace's provider, locked; found is false when it has none (version 0).
func lockProvider(ctx context.Context, tx command.Tx, ws uuid.UUID) (p db.OidcProvider, found bool, err error) {
	p, err = tx.Q.LockOIDCProvider(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.OidcProvider{}, false, nil
	}
	if err != nil {
		return db.OidcProvider{}, false, fmt.Errorf("read the provider: %w", err)
	}
	return p, true, nil
}

func (s *Service) remove(ctx context.Context, tx command.Tx, actor *command.Actor) (RemoveProviderOutput, []command.EntityRef, error) {
	if s == nil {
		return RemoveProviderOutput{}, nil, errNoService
	}
	w, err := tx.Q.LockWorkspace(ctx, actor.Workspace)
	if err != nil {
		return RemoveProviderOutput{}, nil, fmt.Errorf("read the workspace: %w", err)
	}
	if w.SignInMode == ModeOIDC {
		return RemoveProviderOutput{}, nil, ErrSignInModeOIDC.WithDetail("the workspace signs in with this provider, so it cannot be removed: switch it to passwords first")
	}
	old, found, err := lockProvider(ctx, tx, actor.Workspace)
	if err != nil {
		return RemoveProviderOutput{}, nil, err
	}
	if !found {
		return RemoveProviderOutput{}, nil, ErrProviderNotFound //nolint:wrapcheck // an expected outcome, answered as it is
	}
	if err := tx.CheckExpectedVersion(old.Version); err != nil {
		return RemoveProviderOutput{}, nil, fmt.Errorf("oidc provider: %w", err)
	}
	if err := tx.Q.DeleteOIDCProvider(ctx, actor.Workspace); err != nil {
		return RemoveProviderOutput{}, nil, fmt.Errorf("remove the provider: %w", err)
	}
	return RemoveProviderOutput{Removed: s.providerFrom(&old)}, []command.EntityRef{{Type: "oidc_provider", ID: actor.Workspace}}, nil
}

// SignInSettings is what Settings → Sign-in shows: the workspace's mode, the redirect URI to register at
// the provider, and the provider, if any, without its secret.
type SignInSettings struct {
	Mode        string          `json:"mode" enum:"password,oidc" doc:"How the workspace signs in: with passwords, or with its provider"`
	RedirectURI string          `json:"redirectUri" doc:"The redirect URI to register at the provider: <workspace origin>/v1/auth/oidc/callback"`
	Provider    *SignInProvider `json:"provider,omitempty" doc:"The workspace's provider; absent when it has none"`
}

// Reader reads the sign-in settings.
type Reader struct {
	store  *store.Store
	svc    *Service
	origin func(slug string) string
}

// NewReader is a reader of the sign-in settings through st, whose redirect URI is on the origin the
// workspace with a slug is served at (auth.Service.Origin).
func NewReader(st *store.Store, svc *Service, origin func(slug string) string) *Reader {
	return &Reader{store: st, svc: svc, origin: origin}
}

// Settings are the actor's workspace's sign-in settings: owners and admins only (permission members),
// others command.ErrForbidden.
func (r *Reader) Settings(ctx context.Context, actor *command.Actor) (SignInSettings, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return SignInSettings{}, errors.New("oidc: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermMembers) {
		return SignInSettings{}, command.ErrForbidden
	}
	var out SignInSettings
	err := r.store.ReadTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		w, err := q.GetWorkspace(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		out = SignInSettings{Mode: w.SignInMode, RedirectURI: r.origin(w.Slug) + CallbackPath}
		p, err := q.GetOIDCProvider(ctx, actor.Workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the provider: %w", err)
		}
		view := r.svc.providerFrom(&p)
		out.Provider = &view
		return nil
	})
	if err != nil {
		return SignInSettings{}, fmt.Errorf("oidc: sign-in settings: %w", err)
	}
	return out, nil
}
