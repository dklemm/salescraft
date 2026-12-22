package oidc_test

import (
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/oidc"
)

var (
	userA = uuid.MustParse("01900000-0000-7000-8000-00000000000a")
	userB = uuid.MustParse("01900000-0000-7000-8000-00000000000b")
)

func verified(email string) oidc.Claims {
	return oidc.Claims{Subject: "sub-1", Email: email, EmailVerified: true, Name: "Ivy"}
}

// R-4.5.27: who gets in, case by case.
func TestDecide(t *testing.T) {
	signin := func(f oidc.Facts) *oidc.Facts {
		f.Purpose, f.Mode = oidc.PurposeSignIn, oidc.ModeOIDC
		if f.Claims == (oidc.Claims{}) {
			f.Claims = verified("ivy@example.com")
		}
		return &f
	}
	link := func(f oidc.Facts) *oidc.Facts {
		f.Purpose = oidc.PurposeLink
		if f.Mode == "" {
			f.Mode = oidc.ModePassword
		}
		if f.Claims == (oidc.Claims{}) {
			f.Claims = verified("ivy@example.com")
		}
		return &f
	}
	unverified := verified("ivy@example.com")
	unverified.EmailVerified = false
	tests := []struct {
		name  string
		facts *oidc.Facts
		want  oidc.Decision
	}{
		{
			"signin in password mode", &oidc.Facts{Purpose: oidc.PurposeSignIn, Mode: oidc.ModePassword, Claims: verified("ivy@example.com"), IdentityUser: userA, IdentityUserMember: true},
			oidc.Decision{Reason: oidc.ReasonPasswordMode},
		},
		{"an unknown purpose", &oidc.Facts{Purpose: "steal", Mode: oidc.ModeOIDC, Claims: verified("ivy@example.com")}, oidc.Decision{Reason: oidc.ReasonFailed}},
		{"an unverified email of a known identity", signin(oidc.Facts{Claims: unverified, IdentityUser: userA, IdentityUserMember: true}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"an unverified email of a member", signin(oidc.Facts{Claims: unverified, EmailUser: userA, EmailUserMember: true}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"no email", signin(oidc.Facts{Claims: oidc.Claims{Subject: "s", EmailVerified: true}}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"a domain not allowed", signin(oidc.Facts{AllowedDomains: []string{"example.org"}, IdentityUser: userA, IdentityUserMember: true}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"a subdomain of an allowed domain", signin(oidc.Facts{Claims: verified("ivy@eu.example.com"), AllowedDomains: []string{"example.com"}}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{
			"an allowed domain, in capitals", signin(oidc.Facts{Claims: verified("ivy@EXAMPLE.com"), AllowedDomains: []string{"example.org", "example.com"}}),
			oidc.Decision{Action: oidc.Join, LinkIdentity: true},
		},
		{
			"an allowed internationalised domain", signin(oidc.Facts{Claims: verified("ivy@bücher.example"), AllowedDomains: []string{"xn--bcher-kva.example"}}),
			oidc.Decision{Action: oidc.Join, LinkIdentity: true},
		},
		{"blocked", signin(oidc.Facts{Blocked: true, IdentityUser: userA, IdentityUserMember: true}), oidc.Decision{Reason: oidc.ReasonBlocked}},
		{
			"a known identity of a member", signin(oidc.Facts{IdentityUser: userA, IdentityUserMember: true, EmailUser: userB, EmailUserMember: true}),
			oidc.Decision{Action: oidc.SignIn, User: userA},
		},
		{"a known identity of a non-member", signin(oidc.Facts{IdentityUser: userA}), oidc.Decision{Action: oidc.Join, User: userA}},
		{"a member by email", signin(oidc.Facts{EmailUser: userB, EmailUserMember: true}), oidc.Decision{Action: oidc.SignIn, User: userB, LinkIdentity: true}},
		// A user who is no member joins by email only with an open invite here (docs/assumptions/auth.md#a19,
		// built from the review question on providers chosen by another workspace).
		{"a user by email, no member, invited", signin(oidc.Facts{EmailUser: userB, Invited: true}), oidc.Decision{Action: oidc.Join, User: userB, LinkIdentity: true}},
		{"a user by email, no member, not invited", signin(oidc.Facts{EmailUser: userB}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"a user by email linked elsewhere", signin(oidc.Facts{EmailUser: userB, EmailUserMember: true, EmailUserLinked: true}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"someone new", signin(oidc.Facts{}), oidc.Decision{Action: oidc.Join, LinkIdentity: true}},
		{"link without a session", link(oidc.Facts{}), oidc.Decision{Reason: oidc.ReasonFailed}},
		{"link in password mode", link(oidc.Facts{SignedIn: userA, EmailUser: userB}), oidc.Decision{Action: oidc.Link, User: userA, LinkIdentity: true}},
		{"link in oidc mode", link(oidc.Facts{Mode: oidc.ModeOIDC, SignedIn: userA}), oidc.Decision{Action: oidc.Link, User: userA, LinkIdentity: true}},
		{"link again", link(oidc.Facts{SignedIn: userA, IdentityUser: userA}), oidc.Decision{Action: oidc.Link, User: userA}},
		{"link someone else's identity", link(oidc.Facts{SignedIn: userA, IdentityUser: userB}), oidc.Decision{Reason: oidc.ReasonIdentityTaken}},
		{"link a second identity", link(oidc.Facts{SignedIn: userA, SignedInLinked: true}), oidc.Decision{Reason: oidc.ReasonAlreadyLinked}},
		{"link an unverified email", link(oidc.Facts{Claims: unverified, SignedIn: userA}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"link a domain not allowed", link(oidc.Facts{SignedIn: userA, AllowedDomains: []string{"example.org"}}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
	}
	for _, tt := range tests {
		got := oidc.Decide(tt.facts)
		got.Why = ""
		if got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

// facts draws any facts a sign-in could meet: either purpose (or a wrong one), either mode, verified
// or not, emails in a few domains, allowed domains among them, and each user unknown or one of two.
func facts(t *rapid.T) *oidc.Facts {
	domains := []string{"one.test", "two.test", "www.one.test", "ONE.test", "bücher.example"}
	user := rapid.SampledFrom([]uuid.UUID{uuid.Nil, userA, userB})
	allowed := rapid.SliceOfDistinct(rapid.SampledFrom([]string{"one.test", "two.test", "xn--bcher-kva.example"}), rapid.ID).Draw(t, "allowed")
	return &oidc.Facts{
		Purpose: rapid.SampledFrom([]string{oidc.PurposeSignIn, oidc.PurposeLink, "other"}).Draw(t, "purpose"),
		Mode:    rapid.SampledFrom([]string{oidc.ModePassword, oidc.ModeOIDC}).Draw(t, "mode"),
		Claims: oidc.Claims{
			Subject:       rapid.StringMatching(`[a-z0-9-]{1,10}`).Draw(t, "subject"),
			Email:         rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "local") + "@" + rapid.SampledFrom(domains).Draw(t, "domain"),
			EmailVerified: rapid.Bool().Draw(t, "verified"),
		},
		AllowedDomains:     allowed,
		Blocked:            rapid.Bool().Draw(t, "blocked"),
		IdentityUser:       user.Draw(t, "identity user"),
		IdentityUserMember: rapid.Bool().Draw(t, "identity user member"),
		EmailUser:          user.Draw(t, "email user"),
		EmailUserMember:    rapid.Bool().Draw(t, "email user member"),
		EmailUserLinked:    rapid.Bool().Draw(t, "email user linked"),
		Invited:            rapid.Bool().Draw(t, "invited"),
		SignedIn:           user.Draw(t, "signed in"),
		SignedInLinked:     rapid.Bool().Draw(t, "signed in linked"),
	}
}

// allowedDomain is whether the email's domain is one of the allowed ones (or there are none), by
// the rule of R-4.5.19: lower case, the A-label, www. dropped.
func allowedDomain(f *oidc.Facts) bool {
	if len(f.AllowedDomains) == 0 {
		return true
	}
	domain := map[string]string{
		"one.test": "one.test", "www.one.test": "one.test", "ONE.test": "one.test", "two.test": "two.test", "bücher.example": "xn--bcher-kva.example",
	}[f.Claims.Email[len(f.Claims.Email)-len(domainOf(f.Claims.Email)):]]
	for _, d := range f.AllowedDomains {
		if d == domain {
			return true
		}
	}
	return false
}

func domainOf(email string) string {
	for i := len(email) - 1; i >= 0; i-- {
		if email[i] == '@' {
			return email[i+1:]
		}
	}
	return ""
}

// R-4.5.27, properties: an unverified email never links or joins, nor signs in; a disallowed domain
// is refused whatever else holds (as oidc_not_allowed unless the purpose or mode refuses it first); a blocked person never gets in; only a sign-in in oidc mode leads to
// a session (SignIn or Join), and a refusal names no user, links nothing and says why. A user found by
// email who is no member joins only with an open invite (docs/assumptions/auth.md#a19).
func TestDecideProperties(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		f := facts(rt)
		d := oidc.Decide(f)
		session := d.Action == oidc.SignIn || d.Action == oidc.Join
		// The purpose and mode are checked first: a sign-in in password mode is refused as that.
		modeFits := f.Purpose == oidc.PurposeLink || (f.Purpose == oidc.PurposeSignIn && f.Mode == oidc.ModeOIDC)
		switch {
		case !f.Claims.EmailVerified && d.Action != oidc.Refuse:
			rt.Fatalf("an unverified email: %+v", d)
		case !allowedDomain(f) && d.Action != oidc.Refuse,
			!allowedDomain(f) && modeFits && d.Reason != oidc.ReasonNotAllowed:
			rt.Fatalf("a domain not allowed (%s, %v): %+v", f.Claims.Email, f.AllowedDomains, d)
		case f.Blocked && d.Action != oidc.Refuse:
			rt.Fatalf("blocked: %+v", d)
		case session && (f.Purpose != oidc.PurposeSignIn || f.Mode != oidc.ModeOIDC):
			rt.Fatalf("a session for purpose %s in mode %s: %+v", f.Purpose, f.Mode, d)
		case d.Action == oidc.Link && (f.Purpose != oidc.PurposeLink || d.User != f.SignedIn || d.User == uuid.Nil):
			rt.Fatalf("a link of someone other than the signed-in person: %+v", d)
		case d.Action == oidc.Refuse && (d.User != uuid.Nil || d.LinkIdentity || d.Reason == "" || d.Why == ""):
			rt.Fatalf("a refusal that names a user, links or says nothing: %+v", d)
		case d.LinkIdentity && f.IdentityUser != uuid.Nil:
			rt.Fatalf("links an identity that is linked already: %+v", d)
		case d.Action == oidc.SignIn && f.IdentityUser != uuid.Nil && d.User != f.IdentityUser:
			rt.Fatalf("a known identity signs in someone else: %+v", d)
		case d.Action == oidc.Join && d.User != uuid.Nil && d.User != f.IdentityUser && !f.Invited:
			rt.Fatalf("an existing user joins by email without an invite: %+v", d)
		}
	})
}
