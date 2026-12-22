package oidc

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

// StateInfo is the HKDF info the key that seals the sign-in flow's state cookie is derived from
// CRM_SESSION_KEY with (docs/SPEC.md R-4.5.24): a key of its own, apart from the client secrets'.
const StateInfo = "salescraft/oidc-state/v1"

// StateLifetime is how long a started sign-in may take, from the start to the callback.
const StateLifetime = 10 * time.Minute

// stateCookie is the state cookie's name; over HTTPS it carries the __Host- prefix, as the session
// cookie does (R-4.5.3).
const stateCookie = "crm_oidc"

// maxStateCookie bounds the cookie read: a sealed state takes about 350 bytes, 420 with an invite's
// token.
const maxStateCookie = 1024

// errBadState: the state cookie is missing, does not open, is too old, or does not match the callback.
var errBadState = errors.New("oidc: the state of the sign-in does not match")

// flowState is what the state cookie holds, sealed for the workspace: the random state the callback
// must bring back, the nonce the ID token must carry, the PKCE verifier, the purpose, the issuer the
// flow was started with, the user who asked to link (purpose link), the token of the invite's link
// (purpose accept_invite: sealed, so the browser never reads it back) and when it started.
type flowState struct {
	State    string    `json:"s"`
	Nonce    string    `json:"n"`
	Verifier string    `json:"v"`
	Purpose  string    `json:"p"`
	Issuer   string    `json:"i"`
	User     uuid.UUID `json:"u,omitzero"`
	Invite   string    `json:"k,omitempty"`
	Started  int64     `json:"t"`
}

// newFlowState is a fresh state for the purpose at the issuer, started now.
func newFlowState(purpose, issuer string, user uuid.UUID, now time.Time) flowState {
	return flowState{
		State: randomToken(), Nonce: randomToken(), Verifier: oauth2.GenerateVerifier(),
		Purpose: purpose, Issuer: issuer, User: user, Started: now.Unix(),
	}
}

// randomToken is 256 random bits, base64url without padding (43 characters).
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// sealState is the cookie value of the state, sealed for the workspace.
func sealState(s *Sealer, ws uuid.UUID, st *flowState) string {
	plain, _ := json.Marshal(st) //nolint:errchkjson // strings, a uuid and a number always marshal
	return base64.RawURLEncoding.EncodeToString(s.Seal(ws, plain))
}

// openState is the state a cookie value holds, sealed for the workspace and started at most
// StateLifetime before now (and not after it): anything else is errBadState.
func openState(s *Sealer, ws uuid.UUID, value string, now time.Time) (flowState, error) {
	if value == "" || len(value) > maxStateCookie {
		return flowState{}, errBadState
	}
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return flowState{}, errBadState
	}
	plain, err := s.Open(ws, sealed)
	if err != nil {
		return flowState{}, errBadState
	}
	var st flowState
	if err := json.Unmarshal(plain, &st); err != nil {
		return flowState{}, errBadState
	}
	started := time.Unix(st.Started, 0)
	if st.State == "" || st.Nonce == "" || st.Verifier == "" || st.Issuer == "" ||
		!knownPurpose(st.Purpose) || (st.Purpose == PurposeLink) == (st.User == uuid.Nil) ||
		(st.Purpose == PurposeAcceptInvite) == (st.Invite == "") ||
		now.Before(started.Add(-time.Minute)) || !now.Before(started.Add(StateLifetime)) {
		return flowState{}, errBadState
	}
	return st, nil
}

// StateCookieName is the state cookie's name: __Host-crm_oidc over HTTPS, crm_oidc over plain HTTP
// (secure false: local self-hosting).
func StateCookieName(secure bool) string {
	if secure {
		return "__Host-" + stateCookie
	}
	return stateCookie
}

// stateCookieFor is the cookie that carries the sealed state for StateLifetime: HttpOnly, SameSite=Lax
// (the provider sends the browser back with a top-level GET, which carries it), the whole host.
func stateCookieFor(secure bool, value string) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // G124: Secure is false only where workspaces are served over plain HTTP (auth.Cookies)
		Name: StateCookieName(secure), Value: value, Path: "/", MaxAge: int(StateLifetime / time.Second),
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	}
}

// ClearStateCookie is the cookie that removes the state cookie.
func ClearStateCookie(secure bool) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // G124: as stateCookieFor
		Name: StateCookieName(secure), Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	}
}

// Limits of the callback's query.
const (
	maxCallbackQuery = 8 << 10
	maxCode          = 4096
	maxErrorCode     = 256
)

// errBadCallback: the callback's query is not one a provider sends.
var errBadCallback = errors.New("oidc: the callback's query is malformed")

// callbackParams is what a provider sends the browser back with (OpenID Connect Core 1.0 §3.1.2.5 and
// §3.1.2.6; RFC 9207's iss): a code and the state, or an error and the state.
type callbackParams struct {
	Code  string
	State string
	Error string
	Iss   string
}

// parseCallback reads the callback's query: each parameter at most once, the state a token as Start
// made it, a code or an error but not both, each within its limit. Anything else is errBadCallback.
func parseCallback(rawQuery string) (callbackParams, error) {
	if len(rawQuery) > maxCallbackQuery {
		return callbackParams{}, errBadCallback
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return callbackParams{}, errBadCallback
	}
	one := func(name string) (string, bool) {
		v := q[name]
		switch len(v) {
		case 0:
			return "", true
		case 1:
			return v[0], true
		}
		return "", false
	}
	var p callbackParams
	var ok [4]bool
	p.Code, ok[0] = one("code")
	p.State, ok[1] = one("state")
	p.Error, ok[2] = one("error")
	p.Iss, ok[3] = one("iss")
	switch {
	case ok != [4]bool{true, true, true, true}:
		return callbackParams{}, errBadCallback
	case len(p.State) != 43 || !base64url(p.State):
		return callbackParams{}, errBadCallback
	case (p.Code == "") == (p.Error == ""):
		return callbackParams{}, errBadCallback
	case len(p.Code) > maxCode || len(p.Error) > maxErrorCode || len(p.Iss) > MaxIssuer:
		return callbackParams{}, errBadCallback
	}
	return p, nil
}

// base64url reports whether s is unpadded base64url.
func base64url(s string) bool {
	_, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil
}

// sameState reports whether the callback brought back the state the cookie holds, in constant time.
func sameState(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
