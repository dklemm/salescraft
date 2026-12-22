package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
)

// AuthPathPrefix is where sign-in lives: /v1/auth/....
const AuthPathPrefix = "/v1/auth/"

// workspaceKey is the context key of the request's workspace.
type workspaceKey struct{}

// WithWorkspace returns ctx carrying the request's workspace.
func WithWorkspace(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, workspaceKey{}, id)
}

// WorkspaceFrom returns the request's workspace, as ResolveWorkspace found it.
func WorkspaceFrom(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(workspaceKey{}).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// WorkspaceResolver returns the workspace a request's Host header names (auth.Service.ResolveWorkspace).
type WorkspaceResolver func(ctx context.Context, host string) (uuid.UUID, error)

// ResolveWorkspace is the middleware that finds the workspace every /v1 request is for, from its Host
// (the subdomain of the base domain, or the single workspace), and puts it in the request's context. A
// host that names no workspace is answered 404 workspace_not_found.
func ResolveWorkspace(resolve WorkspaceResolver, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := resolve(r.Context(), r.Host)
			if err != nil {
				writeError(w, r, logger, "workspace resolution failed", err)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithWorkspace(r.Context(), id)))
		})
	}
}

// safeMethod reports whether the method only reads (no CSRF token needed).
func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// SessionAuthenticator authenticates a request by its session cookie, in the request's workspace: a
// session of another workspace is not valid here. A write (any method but GET, HEAD and OPTIONS) also
// needs the session's CSRF token in the X-CSRF-Token header (auth.ErrCSRF).
func SessionAuthenticator(svc *auth.Service) Authenticator {
	return func(r *http.Request) (command.Actor, error) {
		_, actor, err := authenticate(r, svc)
		if err != nil {
			return command.Actor{}, err
		}
		return *actor, nil
	}
}

// authenticate is the request's session and actor, the CSRF token checked for writes.
func authenticate(r *http.Request, svc *auth.Service) (auth.Session, *command.Actor, error) {
	ws, ok := WorkspaceFrom(r.Context())
	if !ok {
		return auth.Session{}, nil, command.ErrUnauthenticated
	}
	token, ok := svc.Cookies().SessionToken(r)
	if !ok {
		return auth.Session{}, nil, command.ErrUnauthenticated
	}
	sess, actor, err := svc.Authenticate(r.Context(), ws, token)
	if err != nil {
		return auth.Session{}, nil, err //nolint:wrapcheck // an expected outcome, or wrapped by the service
	}
	if !safeMethod(r.Method) {
		if err := svc.CheckCSRF(&sess, r.Header.Get(auth.HeaderCSRF)); err != nil {
			return auth.Session{}, nil, err //nolint:wrapcheck // an expected outcome
		}
	}
	return sess, actor, nil
}

// ClientIP is the address a request came from: the last X-Forwarded-For entry, which the reverse proxy
// in front of crmd (Caddy, docs/SPEC.md §4.6) appends, otherwise the connection's peer.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		last := xff[len(xff)-1]
		if i := strings.LastIndexByte(last, ','); i >= 0 {
			last = last[i+1:]
		}
		if ip := net.ParseIP(strings.TrimSpace(last)); ip != nil {
			return ip.String()
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// LoginInput is the body of POST /v1/auth/login.
type LoginInput struct {
	Email    string `json:"email" maxLength:"254"`
	Password string `json:"password" maxLength:"128"`
}

// AcceptInviteInput is the body of POST /v1/auth/invites/accept.
type AcceptInviteInput struct {
	Token    string `json:"token" maxLength:"64" doc:"The token from the invitation link (#token=…)."`
	Password string `json:"password" minLength:"12" maxLength:"128" doc:"The password to set (12 to 128 characters); if the invitee has an account with a password, that password."`
	Name     string `json:"name,omitempty" maxLength:"200" doc:"The invitee's name, if they are new."`
}

// ResetRequestInput is the body of POST /v1/auth/password-reset/request.
type ResetRequestInput struct {
	Email string `json:"email" maxLength:"254"`
}

// SetPasswordInput is the body of POST /v1/auth/password-reset/confirm.
type SetPasswordInput struct {
	Token    string `json:"token" maxLength:"64" doc:"The token from the reset or set-password link (#token=…)."`
	Password string `json:"password" minLength:"12" maxLength:"128" doc:"The new password, 12 to 128 characters."`
}

// authRoute is one sign-in endpoint.
type authRoute struct {
	op     *huma.Operation
	in     reflect.Type // nil: no body
	handle func(a *authAPI, w http.ResponseWriter, r *http.Request, in any) error
}

// authRoutes are the sign-in endpoints, described for the OpenAPI document.
func authRoutes(api huma.API) []authRoute {
	reg := api.OpenAPI().Components.Schemas
	problem := problemResponse(reg)
	validation := &huma.Response{Description: "The body does not match the schema, or breaks its rules (invalid_input).", Content: map[string]*huma.MediaType{
		ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
	}}
	setCookie := map[string]*huma.Param{"Set-Cookie": {
		Description: "The session cookie (HttpOnly, SameSite=Lax; __Host- prefixed and Secure over HTTPS) and the CSRF cookie.",
		Schema:      &huma.Schema{Type: huma.TypeString},
	}}
	signedIn := func(desc string) *huma.Response {
		return &huma.Response{Description: desc, Headers: setCookie, Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(reflect.TypeFor[auth.Me](), true, "")},
		}}
	}
	body := func(t reflect.Type) *huma.RequestBody {
		return &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: reg.Schema(t, true, "")}}}
	}
	noWorkspace := "The host names no workspace (workspace_not_found)."
	common := func(rs map[string]*huma.Response) map[string]*huma.Response {
		if _, ok := rs["404"]; !ok {
			rs["404"] = problem(noWorkspace)
		}
		rs["500"] = problem("The server failed.")
		return rs
	}
	busy := "Every password-hashing slot of the server is taken; try again shortly (too_many_attempts)."
	withBody := func(rs map[string]*huma.Response) map[string]*huma.Response {
		rs["400"] = problem("The body is not valid JSON or could not be read.")
		rs["413"] = problem("The body is larger than 1 MiB.")
		rs["415"] = problem("The body is not sent as application/json.")
		rs["422"] = validation
		return common(rs)
	}
	op := func(id, method, path, summary, desc string, in reflect.Type, rs map[string]*huma.Response) *huma.Operation {
		o := &huma.Operation{OperationID: id, Method: method, Path: AuthPathPrefix + path, Summary: summary, Description: desc, Tags: []string{"auth"}, Responses: rs}
		if in != nil {
			o.RequestBody = body(in)
		}
		return o
	}
	return []authRoute{
		{
			op: op("auth.login", http.MethodPost, "login", "Sign in",
				"Signs in to the workspace of the request's host with email and password and sets the session cookie. A wrong email, a wrong password and a user who is no member of the workspace get the same answer.",
				reflect.TypeFor[LoginInput](), withBody(map[string]*huma.Response{
					"200": signedIn("Signed in."),
					"401": problem("The email or password is wrong (invalid_credentials)."),
					"429": problem("Too many sign-in attempts from this address or for this email, or every password-hashing slot of the server is taken (too_many_attempts)."),
				})),
			in: reflect.TypeFor[LoginInput](), handle: (*authAPI).login,
		},
		{
			op: withCSRF(op("auth.logout", http.MethodPost, "logout", "Sign out",
				"Ends the session of the request's cookie and clears the cookies. Needs the X-CSRF-Token header.", nil,
				common(map[string]*huma.Response{
					"204": {Description: "Signed out.", Headers: setCookie},
					"401": problem("No valid session (unauthenticated)."),
					"403": problem("The X-CSRF-Token header is missing or wrong (csrf_token_invalid)."),
				}))),
			handle: (*authAPI).logout,
		},
		{
			op: op("auth.me", http.MethodGet, "me", "Who is signed in",
				"The user, workspace, role and business-line access of the session, and its CSRF token. Renews the session cookie.", nil,
				common(map[string]*huma.Response{
					"200": signedIn("The session's user."),
					"401": problem("No valid session (unauthenticated)."),
				})),
			handle: (*authAPI).me,
		},
		{
			op: op("auth.methods", http.MethodGet, "methods", "How to sign in",
				"How people sign in to the workspace of the request's host: with email and password (mode password), or only with its OpenID Connect provider (mode oidc), and that provider's name if it has one. Needs no session.", nil,
				common(map[string]*huma.Response{
					"200": {Description: "The workspace's sign-in methods.", Content: map[string]*huma.MediaType{
						"application/json": {Schema: reg.Schema(reflect.TypeFor[auth.SignInMethods](), true, "")},
					}},
				})),
			handle: (*authAPI).methods,
		},
		{
			op: op("auth.accept_invite", http.MethodPost, "invites/accept", "Accept an invite",
				"Accepts the invite of the link's token and signs in: creates the user if new with the password chosen (or checks the password of an existing account), and the membership with exactly the invite's role and business-line access. The token works once, for 7 days.",
				reflect.TypeFor[AcceptInviteInput](), withBody(map[string]*huma.Response{
					"200": signedIn("Accepted and signed in."),
					"401": problem("The invitee has an account and the password is not theirs (invalid_credentials)."),
					"404": problem("The host names no workspace (workspace_not_found), or no invite of this workspace has the token (invite_not_found)."),
					"409": problem("The invite was accepted already (invite_accepted), revoked (invite_revoked) or has expired (invite_expired), the invitee is a member already (already_member), or the invitee's email got an account, or its account a password, while accepting (version_conflict: accept again, with that account's password)."),
					"429": problem("The invitee has an account and too many sign-in attempts came from this address or for this email, or every password-hashing slot of the server is taken (too_many_attempts)."),
				})),
			in: reflect.TypeFor[AcceptInviteInput](), handle: (*authAPI).acceptInvite,
		},
		{
			op: op("auth.request_password_reset", http.MethodPost, "password-reset/request", "Request a password reset",
				"Always 202, whether or not the email has an account here. A member of the workspace gets an email with a link that works once, for 1 hour.",
				reflect.TypeFor[ResetRequestInput](), withBody(map[string]*huma.Response{
					"202": {Description: "Accepted. If the email belongs to a member of this workspace, a reset link is on its way."},
				})),
			in: reflect.TypeFor[ResetRequestInput](), handle: (*authAPI).requestReset,
		},
		{
			op: op("auth.set_password", http.MethodPost, "password-reset/confirm", "Set a new password with a link",
				"Sets a new password with the token of a reset link (or the first owner's set-password link) and signs in. Every other session of the user ends.",
				reflect.TypeFor[SetPasswordInput](), withBody(map[string]*huma.Response{
					"200": signedIn("The password is set; signed in."),
					"404": problem("The host names no workspace (workspace_not_found), or the link is unknown here, used, expired or older than the user's last password change (password_link_invalid)."),
					"429": problem(busy),
				})),
			in: reflect.TypeFor[SetPasswordInput](), handle: (*authAPI).setPassword,
		},
	}
}

// csrfParam is the X-CSRF-Token header of an operation that changes something: required with the
// session cookie (R-4.5.8). It is declared optional, because a caller authenticated otherwise than by
// the cookie does not send it.
func csrfParam() *huma.Param {
	return &huma.Param{
		Name: auth.HeaderCSRF, In: "header",
		Description: "The session's CSRF token (csrfToken from sign-in or GET /v1/auth/me). Required with the session cookie: without it, or with another session's, the answer is 403 csrf_token_invalid.",
		Schema:      &huma.Schema{Type: huma.TypeString},
	}
}

// withCSRF declares the X-CSRF-Token header on the operation.
func withCSRF(o *huma.Operation) *huma.Operation {
	o.Parameters = append(o.Parameters, csrfParam())
	return o
}

// describeAuth adds the sign-in operations to the API's OpenAPI document.
func describeAuth(api huma.API) []authRoute {
	routes := authRoutes(api)
	for _, rt := range routes {
		api.OpenAPI().AddOperation(rt.op)
	}
	return routes
}

// authAPI serves the sign-in endpoints.
type authAPI struct {
	svc      *auth.Service
	log      *slog.Logger
	registry huma.Registry
	now      func() time.Time
}

// MountAuth exposes the sign-in endpoints under /v1/auth on the router, which must resolve the
// request's workspace first (ResolveWorkspace).
func MountAuth(r chi.Router, svc *auth.Service, logger *slog.Logger) {
	api := newAPI(r)
	a := &authAPI{svc: svc, log: logger, registry: api.OpenAPI().Components.Schemas, now: time.Now}
	for _, rt := range describeAuth(api) {
		var schema *huma.Schema
		if rt.in != nil {
			schema = rt.op.RequestBody.Content["application/json"].Schema
		}
		api.Adapter().Handle(rt.op, func(ctx huma.Context) {
			req, w := humachi.Unwrap(ctx)
			var in any
			if rt.in != nil {
				var err error
				if in, err = decodeInput(w, req, a.registry, schema, rt.in, MaxBodyBytes); err != nil {
					a.fail(w, req, rt.op.OperationID, err)
					return
				}
			}
			if err := rt.handle(a, w, req, in); err != nil {
				a.fail(w, req, rt.op.OperationID, err)
			}
		})
	}
}

func (a *authAPI) fail(w http.ResponseWriter, r *http.Request, op string, err error) {
	writeError(w, r, a.log, "sign-in request failed", err, "operation", op)
}

// workspace is the request's workspace (ResolveWorkspace runs before every route).
func workspaceOf(r *http.Request) (uuid.UUID, error) {
	ws, ok := WorkspaceFrom(r.Context())
	if !ok {
		return uuid.Nil, command.ErrUnauthenticated
	}
	return ws, nil
}

func (a *authAPI) login(w http.ResponseWriter, r *http.Request, in any) error {
	ws, err := workspaceOf(r)
	if err != nil {
		return err
	}
	body, err := bodyAs[LoginInput](in)
	if err != nil {
		return err
	}
	signed, err := a.svc.Login(r.Context(), ws, body.Email, body.Password, ClientIP(r))
	if err != nil {
		return err //nolint:wrapcheck // an expected outcome, or wrapped by the service
	}
	a.signIn(w, signed.Token, signed.Session.ExpiresAt, &signed.Me)
	return nil
}

func (a *authAPI) logout(w http.ResponseWriter, r *http.Request, _ any) error {
	sess, actor, err := authenticate(r, a.svc)
	if err != nil {
		return err
	}
	if err := a.svc.Logout(r.Context(), actor, &sess); err != nil {
		return err //nolint:wrapcheck // wrapped by the service
	}
	for _, c := range a.svc.Cookies().Clear() {
		http.SetCookie(w, c)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *authAPI) me(w http.ResponseWriter, r *http.Request, _ any) error {
	sess, actor, err := authenticate(r, a.svc)
	if err != nil {
		return err
	}
	me, err := a.svc.Me(r.Context(), actor, &sess)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the service
	}
	token, _ := a.svc.Cookies().SessionToken(r) // authenticate found it
	a.signIn(w, token, sess.ExpiresAt, &me)
	return nil
}

func (a *authAPI) methods(w http.ResponseWriter, r *http.Request, _ any) error {
	ws, err := workspaceOf(r)
	if err != nil {
		return err
	}
	m, err := a.svc.Methods(r.Context(), ws)
	if err != nil {
		return err //nolint:wrapcheck // an expected outcome, or wrapped by the service
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, m)
	return nil
}

func (a *authAPI) acceptInvite(w http.ResponseWriter, r *http.Request, in any) error {
	ws, err := workspaceOf(r)
	if err != nil {
		return err
	}
	body, err := bodyAs[AcceptInviteInput](in)
	if err != nil {
		return err
	}
	signed, err := a.svc.AcceptInvite(r.Context(), ws, body.Token, body.Password, body.Name, ClientIP(r))
	if err != nil {
		return err //nolint:wrapcheck // an expected outcome, or wrapped by the service
	}
	a.signIn(w, signed.Token, signed.Session.ExpiresAt, &signed.Me)
	return nil
}

func (a *authAPI) requestReset(w http.ResponseWriter, r *http.Request, in any) error {
	ws, err := workspaceOf(r)
	if err != nil {
		return err
	}
	body, err := bodyAs[ResetRequestInput](in)
	if err != nil {
		return err
	}
	a.svc.RequestReset(r.Context(), ws, body.Email, ClientIP(r))
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (a *authAPI) setPassword(w http.ResponseWriter, r *http.Request, in any) error {
	ws, err := workspaceOf(r)
	if err != nil {
		return err
	}
	body, err := bodyAs[SetPasswordInput](in)
	if err != nil {
		return err
	}
	signed, err := a.svc.SetPassword(r.Context(), ws, body.Token, body.Password)
	if err != nil {
		return err //nolint:wrapcheck // an expected outcome, or wrapped by the service
	}
	a.signIn(w, signed.Token, signed.Session.ExpiresAt, &signed.Me)
	return nil
}

// bodyAs is the decoded body: decodeInput makes a *T from the route's input type.
func bodyAs[T any](in any) (*T, error) {
	b, ok := in.(*T)
	if !ok {
		return nil, fmt.Errorf("httpapi: the body is %T, want *%s", in, reflect.TypeFor[T]())
	}
	return b, nil
}

// signIn sets the session and CSRF cookies and answers who is signed in.
func (a *authAPI) signIn(w http.ResponseWriter, token string, expires time.Time, me *auth.Me) {
	now := a.now()
	cookies := a.svc.Cookies()
	http.SetCookie(w, cookies.Session(token, expires, now))
	http.SetCookie(w, cookies.CSRF(me.CSRFToken, expires, now))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, me)
}
