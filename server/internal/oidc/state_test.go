package oidc_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/oidc"
)

// The callback's query (R-4.5.25): whatever arrives, parsing never panics; what it accepts has the
// state as Start makes it, exactly one of a code and an error, each within its limit, and each
// parameter once; and a query a provider sends is read back exactly.
func FuzzCallbackQuery(f *testing.F) {
	state := strings.Repeat("A", 43)
	for _, seed := range []string{
		"code=abc&state=" + state,
		"code=abc&state=" + state + "&iss=https%3A%2F%2Fidp.example&session_state=x",
		"error=access_denied&state=" + state,
		"code=a&code=b&state=" + state,
		"code=abc&error=x&state=" + state,
		"state=short&code=x",
		"%zz",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		p, err := oidc.ParseCallback(raw)
		if err != nil {
			return
		}
		q, qerr := url.ParseQuery(raw)
		switch {
		case qerr != nil:
			t.Fatalf("accepted a query url.ParseQuery refuses: %q", raw)
		case len(p.State) != 43 || (p.Code == "") == (p.Error == ""):
			t.Fatalf("accepted %+v from %q", p, raw)
		case len(q["code"]) > 1 || len(q["state"]) != 1 || len(q["error"]) > 1 || len(q["iss"]) > 1:
			t.Fatalf("accepted a repeated parameter: %q", raw)
		case p.Code != q.Get("code") || p.State != q.Get("state") || p.Error != q.Get("error") || p.Iss != q.Get("iss"):
			t.Fatalf("read %+v from %q", p, raw)
		}
		// Encoded as a provider sends it (bytes a raw query held may take three times the room).
		encoded := url.Values{"code": {p.Code}, "state": {p.State}, "error": {p.Error}, "iss": {p.Iss}}.Encode()
		if len(encoded) > 8<<10 {
			return
		}
		back, err := oidc.ParseCallback(encoded)
		if err != nil || back != p {
			t.Fatalf("read back %+v, %v; want %+v", back, err, p)
		}
	})
}

// The state cookie (R-4.5.24): a value that is not what Start sealed for this workspace never opens,
// and opening never panics; what Start seals opens for 10 minutes, for its workspace only, and holds
// exactly what was sealed.
func FuzzStateCookie(f *testing.F) {
	svc := oidc.New(&oidc.Config{SessionKey: sessionKey})
	ws, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	now := time.Unix(1_800_000_000, 0)
	st := oidc.NewFlowState(oidc.PurposeSignIn, "https://idp.example", uuid.Nil, now)
	sealed := svc.SealState(ws, &st)
	for _, seed := range []string{sealed, sealed[:len(sealed)-1], sealed + "A", strings.ToUpper(sealed), "", "%%%", strings.Repeat("A", 2000)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		got, err := svc.OpenState(ws, value, now)
		if value == sealed {
			if err != nil || got != st {
				t.Fatalf("the sealed state opens as %+v, %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("a value Start never sealed opened: %q → %+v", value, got)
		}
		if _, err := svc.OpenState(other, value, now); err == nil {
			t.Fatalf("opened for another workspace: %q", value)
		}
	})
}

// The state cookie lasts 10 minutes and is for one purpose: a link names its user, a sign-in none.
func TestStateCookieLifetime(t *testing.T) {
	svc := oidc.New(&oidc.Config{SessionKey: sessionKey})
	ws := uuid.Must(uuid.NewV7())
	now := time.Unix(1_800_000_000, 0)
	st := oidc.NewFlowState(oidc.PurposeLink, "https://idp.example", uuid.Must(uuid.NewV7()), now)
	sealed := svc.SealState(ws, &st)
	for _, tc := range []struct {
		at   time.Duration
		open bool
	}{{0, true}, {oidc.StateLifetime - time.Second, true}, {oidc.StateLifetime, false}, {-2 * time.Minute, false}} {
		if _, err := svc.OpenState(ws, sealed, now.Add(tc.at)); (err == nil) != tc.open {
			t.Errorf("at %v: %v, want open %v", tc.at, err, tc.open)
		}
	}
	other := oidc.New(&oidc.Config{SessionKey: []byte("another key, another key, another")})
	if _, err := other.OpenState(ws, sealed, now); err == nil {
		t.Error("opened under another session key")
	}
	for _, bad := range []oidc.FlowState{
		func() oidc.FlowState { s := st; s.User = uuid.Nil; return s }(),
		func() oidc.FlowState { s := st; s.Purpose = oidc.PurposeSignIn; return s }(),
		func() oidc.FlowState { s := st; s.Purpose = "other"; return s }(),
		func() oidc.FlowState { s := st; s.Nonce = ""; return s }(),
	} {
		if _, err := svc.OpenState(ws, svc.SealState(ws, &bad), now); err == nil {
			t.Errorf("opened %+v", bad)
		}
	}
	if c := oidc.StateCookieName(true); c != "__Host-crm_oidc" {
		t.Errorf("cookie name over https: %s", c)
	}
	if c := oidc.StateCookieName(false); c != "crm_oidc" {
		t.Errorf("cookie name over http: %s", c)
	}
}
