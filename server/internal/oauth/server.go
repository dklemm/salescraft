// Package oauth is crmd's OAuth 2.1 authorisation server for MCP clients (docs/SPEC.md R-3.13.12 to
// R-3.13.16; docs/proposals/agents.md §3.4). Each workspace is an authorisation server of its own (the
// issuer is its origin) for one protected resource, its /mcp.
//
// A client is known by a Client ID Metadata Document (its client_id is the document's https URL, which
// crmd fetches from public addresses only) or registers dynamically (RFC 7591). It sends the person to
// /oauth/authorize with a PKCE S256 challenge; crmd checks the request, stores it and opens the web
// app's consent page (/connect), where an owner or admin binds the grant to an Agent (oauth.authorize).
// The client exchanges the single-use code at /oauth/token for an opaque access token (crm_oa_…, one
// hour, only for the workspace's /mcp) and a refresh token (crm_or_…, rotated on every use; a reused
// one revokes the grant). The tokens act as the agent, like its API tokens. /oauth/revoke (RFC 7009)
// and oauth_grant.revoke disconnect it.
//
// Every change is a command: registering, storing a request, deciding it, issuing and revoking tokens
// (a reused refresh token's grant too). Only rotating a refresh token, which slides the grant like a
// session (and clears the grant's expired codes and tokens), writes without an event.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The paths crmd serves the authorisation server at, on each workspace's host.
const (
	ResourcePath         = "/mcp"
	ResourceMetadataPath = "/.well-known/oauth-protected-resource"
	AuthServerMetadata   = "/.well-known/oauth-authorization-server"
	AuthorizePath        = "/oauth/authorize"
	TokenPath            = "/oauth/token" //nolint:gosec // G101: a path, no credential
	RegisterPath         = "/oauth/register"
	RevokePath           = "/oauth/revoke"
	ConsentPath          = "/connect"
	maxForm              = 16 << 10
	maxState             = 1024
)

// The limits per client address (docs/SPEC.md R-3.13.13): each registration and each request makes a
// row and an event, and the token endpoint is where codes and refresh tokens would be guessed.
var (
	RegisterPerIP  = auth.Limit{Max: 20, Window: time.Hour}
	AuthorizePerIP = auth.Limit{Max: 60, Window: 10 * time.Minute}
	TokenPerIP     = auth.Limit{Max: 300, Window: 10 * time.Minute}
)

// Config is what the server needs.
type Config struct {
	Store *store.Store
	// Origin is the origin of the workspace the request's host names (https://<slug>.<domain>, or
	// CRM_PUBLIC_URL): the issuer; the resource is it with /mcp.
	Origin func(r *http.Request) string
	// Fetcher reads Client ID Metadata Documents (nil: NewFetcher()).
	Fetcher        *Fetcher
	Logger         *slog.Logger
	TracerProvider trace.TracerProvider
	// Now is the clock (nil: time.Now).
	Now func() time.Time
}

// Server serves the authorisation server's endpoints and its metadata.
type Server struct {
	store   *store.Store
	origin  func(*http.Request) string
	fetcher *Fetcher
	log     *slog.Logger
	tracer  trace.Tracer
	now     func() time.Time
	layer   *command.Layer

	registerLimit, authorizeLimit, tokenLimit *auth.Limiter
}

// New is the server.
func New(cfg *Config) *Server {
	s := &Server{store: cfg.Store, origin: cfg.Origin, fetcher: cfg.Fetcher, log: cfg.Logger, now: cfg.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if s.fetcher == nil {
		s.fetcher = NewFetcher()
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	tp := cfg.TracerProvider
	if tp == nil {
		tp = noop.NewTracerProvider()
	}
	s.tracer = tp.Tracer("github.com/chaordic-io/crm/server/internal/oauth")
	s.layer = command.NewLayer(cfg.Store, command.MustRegistry(ownCommands(s.now)...), command.WithTracerProvider(tp))
	s.registerLimit = auth.NewLimiter(RegisterPerIP, s.now)
	s.authorizeLimit = auth.NewLimiter(AuthorizePerIP, s.now)
	s.tokenLimit = auth.NewLimiter(TokenPerIP, s.now)
	return s
}

// Mount serves the endpoints on a router whose requests carry their workspace (httpapi.ResolveWorkspace).
func (s *Server) Mount(r chi.Router) {
	r.Get(ResourceMetadataPath, s.resourceMetadata)
	r.Get(ResourceMetadataPath+ResourcePath, s.resourceMetadata)
	r.Get(AuthServerMetadata, s.serverMetadata)
	r.Post(RegisterPath, s.register)
	r.Get(AuthorizePath, s.authorize)
	r.Post(TokenPath, s.token)
	r.Post(RevokePath, s.revoke)
}

// Resource is the protected resource of the request's workspace: its /mcp.
func (s *Server) Resource(r *http.Request) string { return s.origin(r) + ResourcePath }

// ResourceMetadataURL is where the request's workspace publishes its protected resource metadata (RFC
// 9728 §3.1: the well-known path, then the resource's path).
func (s *Server) ResourceMetadataURL(r *http.Request) string {
	return s.origin(r) + ResourceMetadataPath + ResourcePath
}

// ScopesSupported are the scopes a client may ask for, in order.
var ScopesSupported = scopeStrings(agent.Scopes)

// ChallengeHeader is the WWW-Authenticate header of a request to the protected resource without a
// valid token (RFC 6750 §3, RFC 9728 §5.1): the Bearer scheme with the metadata's URL and the scopes,
// and errorCode (invalid_token, insufficient_scope) when the request presented a token.
func ChallengeHeader(metadataURL, errorCode string) string {
	var b strings.Builder
	b.WriteString("Bearer ")
	if errorCode != "" {
		b.WriteString(`error=` + quote(errorCode) + ", ")
	}
	b.WriteString(`resource_metadata=` + quote(metadataURL) + ", ")
	b.WriteString(`scope=` + quote(strings.Join(ScopesSupported, " ")))
	return b.String()
}

// quote is s as an RFC 9110 quoted-string: in double quotes, with every double quote and backslash
// escaped, and characters a header cannot hold (control characters but tab) dropped.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 && c != '\t', c == 0x7f:
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// resourceMetadata answers the protected resource metadata (RFC 9728).
func (s *Server) resourceMetadata(w http.ResponseWriter, r *http.Request) {
	_, span := s.tracer.Start(r.Context(), "oauth resource_metadata")
	defer span.End()
	writeMetadata(w, map[string]any{
		"resource":                 s.Resource(r),
		"authorization_servers":    []string{s.origin(r)},
		"scopes_supported":         ScopesSupported,
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "CRM",
	})
}

// serverMetadata answers the authorisation server metadata (RFC 8414).
func (s *Server) serverMetadata(w http.ResponseWriter, r *http.Request) {
	_, span := s.tracer.Start(r.Context(), "oauth server_metadata")
	defer span.End()
	issuer := s.origin(r)
	writeMetadata(w, map[string]any{
		"issuer":                                         issuer,
		"authorization_endpoint":                         issuer + AuthorizePath,
		"token_endpoint":                                 issuer + TokenPath,
		"registration_endpoint":                          issuer + RegisterPath,
		"revocation_endpoint":                            issuer + RevokePath,
		"scopes_supported":                               ScopesSupported,
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// writeMetadata answers a metadata document: public, so any origin may read it, and cacheable.
func writeMetadata(w http.ResponseWriter, v any) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, _ := json.Marshal(v) //nolint:errchkjson // strings, numbers, booleans and slices of them
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a failed write means the client has gone
}

// oauthError is an error answer of the token, registration and revocation endpoints (RFC 6749 §5.2,
// RFC 7591 §3.2.2): its code and description, and the request's trace id, for support.
type oauthError struct {
	Error       string `json:"error"`
	Description string `json:"error_description,omitempty"`
	TraceID     string `json:"traceId,omitempty"`
}

// writeError answers an OAuth error. It is never logged: every OAuth error is the client's.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, oauthError{Error: code, Description: description, TraceID: httpapi.NewProblem(r.Context(), status, code, "").TraceID})
}

// fail answers a failure of the server: logged once at error level, server_error to the client.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, span trace.Span, msg string, err error) {
	span.RecordError(err)
	span.SetStatus(codes.Error, msg)
	s.log.ErrorContext(r.Context(), msg, "error", err.Error())
	writeError(w, r, http.StatusInternalServerError, "server_error", "")
}

// limited answers 429 for a client address over the limit, and reports whether it did.
func limited(w http.ResponseWriter, r *http.Request, l *auth.Limiter, limit auth.Limit) bool {
	if l.Allow(httpapi.ClientIP(r)) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(limit.Window.Seconds())))
	writeError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many requests from this address; try again later")
	return true
}

// workspace is the request's workspace; ResolveWorkspace runs before every route.
func workspace(r *http.Request) uuid.UUID {
	ws, _ := httpapi.WorkspaceFrom(r.Context())
	return ws
}

// system is crmd itself in the workspace: what registers clients and stores requests.
func system(ws uuid.UUID) *command.Actor {
	return &command.Actor{Kind: command.ActorSystem, Workspace: ws}
}

// registration is the part of an RFC 7591 registration request crmd reads.
type registration struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
}

// check reports the RFC 7591 error of a registration crmd refuses, or "".
func (reg *registration) check() (code, description string) {
	if len(reg.RedirectURIs) == 0 || len(reg.RedirectURIs) > MaxRedirectURIs {
		return "invalid_redirect_uri", "register 1 to 10 redirect_uris"
	}
	for _, u := range reg.RedirectURIs {
		if why := CheckRedirectURI(u); why != "" {
			return "invalid_redirect_uri", why
		}
	}
	if reg.TokenEndpointAuthMethod != "" && reg.TokenEndpointAuthMethod != "none" {
		return "invalid_client_metadata", "only public clients can register: token_endpoint_auth_method none"
	}
	for _, g := range reg.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return "invalid_client_metadata", "grant_types are authorization_code and refresh_token"
		}
	}
	for _, t := range reg.ResponseTypes {
		if t != "code" {
			return "invalid_client_metadata", "response_types is code"
		}
	}
	return "", ""
}

// register is Dynamic Client Registration (RFC 7591): a public client with its redirect URIs.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	ctx, span := s.tracer.Start(r.Context(), "oauth register")
	defer span.End()
	r = r.WithContext(ctx)
	if limited(w, r, s.registerLimit, RegisterPerIP) {
		return
	}
	var reg registration
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, r, http.StatusBadRequest, "invalid_client_metadata", "send the registration as application/json")
		return
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxForm)).Decode(&reg); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_client_metadata", "the body is no JSON object of client metadata")
		return
	}
	if code, why := reg.check(); code != "" {
		writeError(w, r, http.StatusBadRequest, code, why)
		return
	}
	name := clientName(reg.ClientName, RedirectHost(reg.RedirectURIs[0]))
	res, err := s.layer.Run(ctx, system(workspace(r)), "oauth_client.register", RegisterInput{ClientName: name, RedirectURIs: reg.RedirectURIs}, command.Options{})
	if err != nil {
		s.fail(w, r, span, "oauth: register a client", err)
		return
	}
	c, _ := res.Output.(Registered)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ClientID.String(),
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.ClientName,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// client is the client a client_id names, by its metadata document or its registration; ok false
// with the consent page's error code when there is none.
func (s *Server) client(ctx context.Context, ws uuid.UUID, clientID string) (ClientMetadata, ClientKind, string, error) {
	if IsMetadataURL(clientID) {
		meta, err := s.fetcher.Fetch(ctx, clientID)
		if err != nil {
			// The client's own document failed it: a warning about the client, not a failure of ours.
			s.log.WarnContext(ctx, "oauth: client metadata document refused", "reason", err.Error())
			return ClientMetadata{}, "", "client_metadata_unavailable", nil
		}
		return meta, ClientMetadataDocument, "", nil
	}
	id, ok := registeredID(clientID)
	if !ok {
		return ClientMetadata{}, "", "invalid_client", nil
	}
	var meta ClientMetadata
	found := false
	err := s.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		c, err := q.GetOAuthClient(ctx, db.GetOAuthClientParams{WorkspaceID: ws, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the client: %w", err)
		}
		found, meta = true, ClientMetadata{ClientID: clientID, Name: c.ClientName, RedirectURIs: c.RedirectUris}
		return nil
	})
	switch {
	case err != nil:
		return ClientMetadata{}, "", "", fmt.Errorf("oauth: %w", err)
	case !found:
		return ClientMetadata{}, "", "invalid_client", nil
	}
	return meta, ClientRegistered, "", nil
}

// registeredID is the id of a registered client a client_id names: a UUIDv7, as crmd gives them.
func registeredID(clientID string) (uuid.UUID, bool) {
	id, err := uuid.Parse(clientID)
	return id, err == nil && id.Version() == 7 && id.String() == clientID
}

// toConsent sends the browser to the consent page: with the request to decide, or with the error of
// a request whose client or redirect URI cannot be trusted, which is never sent back to the client.
func (s *Server) toConsent(w http.ResponseWriter, r *http.Request, fragment string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.origin(r)+ConsentPath+"#"+fragment, http.StatusFound)
}

// single is the request's one value of each parameter: ok false when one of them is given twice
// (RFC 6749 §3.1).
func single(values url.Values, names ...string) (map[string]string, bool) {
	out := make(map[string]string, len(names))
	for _, n := range names {
		if len(values[n]) > 1 {
			return nil, false
		}
		out[n] = values.Get(n)
	}
	return out, true
}

// authorize checks an authorisation request (RFC 6749 §4.1.1, RFC 7636, RFC 8707), stores it and sends
// the browser to the consent page. A request whose client or redirect URI is not valid goes to the
// consent page's error; every other refusal goes back to the client's redirect URI, with iss (RFC 9207).
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	ctx, span := s.tracer.Start(r.Context(), "oauth authorize")
	defer span.End()
	r = r.WithContext(ctx)
	if limited(w, r, s.authorizeLimit, AuthorizePerIP) {
		return
	}
	p, ok := single(r.URL.Query(), "client_id", "redirect_uri", "response_type", "code_challenge", "code_challenge_method", "scope", "state", "resource")
	if !ok {
		s.toConsent(w, r, "error=invalid_request")
		return
	}
	ws := workspace(r)
	meta, kind, problem, err := s.client(ctx, ws, p["client_id"])
	if err != nil {
		s.fail(w, r, span, "oauth: read the client", err)
		return
	}
	if problem != "" {
		s.toConsent(w, r, "error="+problem)
		return
	}
	redirect, ok := matchRedirect(meta.RedirectURIs, p["redirect_uri"])
	if !ok {
		s.toConsent(w, r, "error=invalid_redirect_uri")
		return
	}
	refuse := func(code, description string) {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, withParams(redirect, url.Values{
			"error": {code}, "error_description": {description}, "state": {p["state"]}, "iss": {s.origin(r)},
		}), http.StatusFound)
	}
	scopes, scoped := normalScopes(p["scope"])
	switch {
	case p["response_type"] != "code":
		refuse("unsupported_response_type", "response_type is code")
	case !ValidChallenge(p["code_challenge"]) || p["code_challenge_method"] != "S256":
		refuse("invalid_request", "PKCE is required: a code_challenge with code_challenge_method S256")
	case len(p["state"]) > maxState:
		refuse("invalid_request", "state is at most 1024 characters")
	case !plainText(p["state"]):
		refuse("invalid_request", "state is UTF-8 text without control characters")
	case !scoped:
		refuse("invalid_scope", "the scopes are crm:read and crm:write")
	case p["resource"] != "" && !sameResource(p["resource"], s.Resource(r)):
		refuse("invalid_target", "the resource is this workspace's "+s.Resource(r))
	default:
		res, err := s.layer.Run(ctx, system(ws), "oauth_request.create", RequestInput{
			ClientID: meta.ClientID, ClientKind: kind, ClientName: meta.Name, RedirectURI: redirect, Scopes: scopes,
			State: p["state"], CodeChallenge: p["code_challenge"], Resource: s.Resource(r),
		}, command.Options{})
		if err != nil {
			s.fail(w, r, span, "oauth: store the request", err)
			return
		}
		req, _ := res.Output.(ConnectRequest)
		s.toConsent(w, r, "request="+req.ID.String())
	}
}

// tokenAnswer is the token endpoint's answer (RFC 6749 §5.1).
type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// form is the request's form body (application/x-www-form-urlencoded, at most 16 KiB): its one value
// of each parameter; ok false with the error answered.
func form(w http.ResponseWriter, r *http.Request, names ...string) (map[string]string, bool) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/x-www-form-urlencoded" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "send the parameters as application/x-www-form-urlencoded")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "the body is no form of at most 16 KiB")
		return nil, false
	}
	p, ok := single(r.PostForm, names...)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "a parameter is given twice")
	}
	return p, ok
}

// plainText reports whether a client's parameter is valid UTF-8 without control characters: what
// the database's text and jsonb columns store, and what no OAuth parameter needs (a NUL or invalid
// UTF-8 would otherwise fail the write as crmd's own failure).
func plainText(s string) bool { return utf8.ValidString(s) && !command.HasControl(s) }

// token is the token endpoint: the authorization_code grant (a command, oauth.token_issue, as the
// grant's agent) and the refresh_token grant (rotation, no event).
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	ctx, span := s.tracer.Start(r.Context(), "oauth token")
	defer span.End()
	r = r.WithContext(ctx)
	if limited(w, r, s.tokenLimit, TokenPerIP) {
		return
	}
	p, ok := form(w, r, "grant_type", "code", "code_verifier", "redirect_uri", "client_id", "resource", "refresh_token", "scope")
	if !ok {
		return
	}
	if p["client_id"] == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "client_id is required")
		return
	}
	var (
		out Issued
		err error
	)
	switch p["grant_type"] {
	case "authorization_code":
		out, err = s.exchange(ctx, workspace(r), p)
	case "refresh_token":
		out, err = s.refresh(ctx, workspace(r), p)
	case "":
		writeError(w, r, http.StatusBadRequest, "invalid_request", "grant_type is required")
		return
	default:
		writeError(w, r, http.StatusBadRequest, "unsupported_grant_type", "the grant types are authorization_code and refresh_token")
		return
	}
	if e, ok := errors.AsType[*command.Error](err); ok && e.Kind == command.KindInvalid {
		writeError(w, r, http.StatusBadRequest, e.Code, e.Detail)
		return
	}
	if err != nil {
		s.fail(w, r, span, "oauth: issue tokens", err)
		return
	}
	if out.Revoked {
		s.log.WarnContext(ctx, "oauth: a code or refresh token was used twice; its grant was revoked", "grant_id", out.GrantID.String())
		writeError(w, r, http.StatusBadRequest, "invalid_grant", "the code or refresh token was used before: every token of it was revoked")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, tokenAnswer{
		AccessToken: out.AccessToken, TokenType: "Bearer", ExpiresIn: out.ExpiresIn, RefreshToken: out.RefreshToken, Scope: strings.Join(out.Scopes, " "),
	})
}

// exchange is the authorization_code grant: oauth.token_issue run as the code's agent.
func (s *Server) exchange(ctx context.Context, ws uuid.UUID, p map[string]string) (Issued, error) {
	hash, ok := ParseSecret(CodePrefix, p["code"])
	if !ok {
		return Issued{}, errGrantInvalid
	}
	var (
		row   db.GetOAuthCodeByHashRow
		found bool
	)
	err := s.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		row, err = q.GetOAuthCodeByHash(ctx, db.GetOAuthCodeByHashParams{WorkspaceID: ws, CodeHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return Issued{}, fmt.Errorf("oauth: read the code: %w", err)
	}
	if !found || row.ClientID != p["client_id"] {
		return Issued{}, errGrantInvalid
	}
	actor := &command.Actor{Kind: command.ActorAgent, ID: row.AgentID, Workspace: ws, Role: command.RoleMember}
	res, err := s.layer.Run(ctx, actor, "oauth.token_issue", IssueInput{
		Code: p["code"], CodeVerifier: p["code_verifier"], RedirectURI: p["redirect_uri"], ClientID: p["client_id"], Resource: p["resource"],
	}, command.Options{})
	if err != nil {
		return Issued{}, err //nolint:wrapcheck // the command's own outcome
	}
	out, _ := res.Output.(Issued)
	return out, nil
}

// refresh is the refresh_token grant: the refresh token of this client, unused, unexpired, of a live
// grant of an active agent, is used up and a new access and refresh token issued, without an event
// (the grant slides like a session). A scope may ask for no more than the grant's; asking for less
// narrows the new access token to it (RFC 6749 §6), while the new refresh token keeps the grant's.
// One used before revokes the grant, as a command with its event (oauth.token_revoke, reused).
//
// It locks the grant before the token, in the order revoking a grant does, so a refresh and a
// disconnect of the same grant wait for each other instead of deadlocking.
func (s *Server) refresh(ctx context.Context, ws uuid.UUID, p map[string]string) (Issued, error) {
	hash, ok := ParseSecret(RefreshTokenPrefix, p["refresh_token"])
	if !ok {
		return Issued{}, errGrantInvalid
	}
	now := s.now()
	var (
		out    Issued
		reused *db.LockOAuthTokenByHashRow
	)
	invalid := error(nil)
	err := s.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		grantID, err := q.GetOAuthTokenGrant(ctx, db.GetOAuthTokenGrantParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = errGrantInvalid
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the token: %w", err)
		}
		if _, err = q.LockOAuthGrant(ctx, db.LockOAuthGrantParams{WorkspaceID: ws, ID: grantID}); err != nil {
			return fmt.Errorf("read the grant: %w", err)
		}
		t, err := q.LockOAuthTokenByHash(ctx, db.LockOAuthTokenByHashParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = errGrantInvalid // deleted, expired, since it was read
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the token: %w", err)
		}
		if t.Kind != "refresh" || t.ClientID != p["client_id"] || t.RevokedAt != nil || t.GrantRevokedAt != nil {
			invalid = errGrantInvalid
			return nil
		}
		if t.UsedAt != nil {
			reused = &t
			return nil
		}
		live, err := agentActive(ctx, q, ws, t.AgentID)
		if err != nil {
			return err
		}
		if !now.Before(t.ExpiresAt) || !live || (p["resource"] != "" && !sameResource(p["resource"], t.Resource)) {
			invalid = errGrantInvalid
			return nil
		}
		scopes := t.TokenScopes
		if p["scope"] != "" {
			asked, ok := normalScopes(p["scope"])
			if !ok || len(asked) > len(t.TokenScopes) {
				invalid = command.Invalid("invalid_scope", "a refresh asks for no scope beyond the grant's")
				return nil
			}
			scopes = asked
		}
		if err = q.UseOAuthToken(ctx, db.UseOAuthTokenParams{WorkspaceID: ws, ID: t.ID, Now: now}); err != nil {
			return fmt.Errorf("use the token: %w", err)
		}
		access, refresh, err := issueTokens(ctx, q, ws, t.GrantID, t.Resource, scopes, t.TokenScopes, now)
		if err != nil {
			return err
		}
		if err := q.TouchOAuthGrant(ctx, db.TouchOAuthGrantParams{WorkspaceID: ws, ID: t.GrantID, Now: now, StaleBefore: now.Add(-touchInterval)}); err != nil {
			return fmt.Errorf("record the grant's use: %w", err)
		}
		out = Issued{GrantID: t.GrantID, Scopes: scopes, AccessToken: access, RefreshToken: refresh, ExpiresIn: int(AccessTokenLifetime.Seconds())}
		return nil
	})
	if err != nil {
		return Issued{}, fmt.Errorf("oauth: refresh: %w", err)
	}
	if invalid != nil {
		return Issued{}, invalid
	}
	if reused != nil {
		// Someone else may hold the token: everything of the grant stops working, recorded as an event.
		actor := &command.Actor{Kind: command.ActorAgent, ID: reused.AgentID, Workspace: ws, Role: command.RoleMember}
		if _, err := s.layer.Run(ctx, actor, "oauth.token_revoke", RevokeInput{GrantID: reused.GrantID, Reused: true}, command.Options{}); err != nil {
			return Issued{}, fmt.Errorf("oauth: revoke a reused refresh token's grant: %w", err)
		}
		return Issued{GrantID: reused.GrantID, Scopes: reused.Scopes, Revoked: true}, nil
	}
	return out, nil
}

// revoke is token revocation (RFC 7009): an access or refresh token of the client revokes its grant
// and every token of it (oauth.token_revoke, as the grant's agent). Any other token, or one of another
// client, changes nothing; the answer is 200 either way.
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	ctx, span := s.tracer.Start(r.Context(), "oauth revoke")
	defer span.End()
	r = r.WithContext(ctx)
	if limited(w, r, s.tokenLimit, TokenPerIP) {
		return
	}
	p, ok := form(w, r, "token", "token_type_hint", "client_id")
	if !ok {
		return
	}
	if p["token"] == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	hash, ok := ParseSecret(AccessTokenPrefix, p["token"])
	if !ok {
		hash, ok = ParseSecret(RefreshTokenPrefix, p["token"])
	}
	if ok {
		if err := s.revokeHash(ctx, workspace(r), hash, p["client_id"]); err != nil {
			s.fail(w, r, span, "oauth: revoke a token", err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// revokeHash revokes the grant of the client's token with the hash, if there is one.
func (s *Server) revokeHash(ctx context.Context, ws uuid.UUID, hash []byte, clientID string) error {
	var (
		t     db.LockOAuthTokenByHashRow
		found bool
	)
	err := s.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		t, err = q.LockOAuthTokenByHash(ctx, db.LockOAuthTokenByHashParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return fmt.Errorf("oauth: read the token: %w", err)
	}
	if !found || t.ClientID != clientID || t.GrantRevokedAt != nil {
		return nil
	}
	actor := &command.Actor{Kind: command.ActorAgent, ID: t.AgentID, Workspace: ws, Role: command.RoleMember}
	if _, err := s.layer.Run(ctx, actor, "oauth.token_revoke", RevokeInput{GrantID: t.GrantID}, command.Options{}); err != nil {
		return fmt.Errorf("oauth: %w", err)
	}
	return nil
}
