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
	accept := func(f oidc.Facts) *oidc.Facts {
		f.Purpose, f.Mode = oidc.PurposeAcceptInvite, oidc.ModeOIDC
		if f.Claims == (oidc.Claims{}) {
			f.Claims = verified("ivy@elsewhere.example")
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
		// A user who is no member never joins by email: only through their invite's one-time link
		// (docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md).
		{"a user by email, no member", signin(oidc.Facts{EmailUser: userB}), oidc.Decision{Reason: oidc.ReasonInviteLinkNeeded}},
		{"a user by email, no member, blocked", signin(oidc.Facts{EmailUser: userB, Blocked: true}), oidc.Decision{Reason: oidc.ReasonBlocked}},
		{"a user by email linked elsewhere", signin(oidc.Facts{EmailUser: userB, EmailUserMember: true, EmailUserLinked: true}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"someone new", signin(oidc.Facts{}), oidc.Decision{Action: oidc.Join, LinkIdentity: true}},
		// Accepting an invite: the token is the proof, whatever email the provider sends.
		{"accept in password mode", &oidc.Facts{Purpose: oidc.PurposeAcceptInvite, Mode: oidc.ModePassword, Claims: verified("ivy@example.com"), InviteUser: userB}, oidc.Decision{Reason: oidc.ReasonPasswordMode}},
		{"accept with an unverified email", accept(oidc.Facts{Claims: unverified, InviteUser: userB}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"accept with a domain not allowed", accept(oidc.Facts{AllowedDomains: []string{"example.org"}, InviteUser: userB}), oidc.Decision{Reason: oidc.ReasonNotAllowed}},
		{"accept an unknown token", accept(oidc.Facts{InviteRefusal: "invite_not_found"}), oidc.Decision{Reason: "invite_not_found"}},
		{"accept an expired invite", accept(oidc.Facts{InviteRefusal: "invite_expired", InviteUser: userB}), oidc.Decision{Reason: "invite_expired"}},
		{"accept as an existing user", accept(oidc.Facts{InviteUser: userB, EmailUser: userA, EmailUserMember: true}), oidc.Decision{Action: oidc.AcceptInvite, User: userB, LinkIdentity: true}},
		{"accept as someone new", accept(oidc.Facts{}), oidc.Decision{Action: oidc.AcceptInvite, LinkIdentity: true}},
		{"accept while blocked", accept(oidc.Facts{InviteUser: userB, Blocked: true}), oidc.Decision{Action: oidc.AcceptInvite, User: userB, LinkIdentity: true}},
		{"accept with the invitee's identity", accept(oidc.Facts{InviteUser: userB, IdentityUser: userB}), oidc.Decision{Action: oidc.AcceptInvite, User: userB}},
		{"accept with another user's identity", accept(oidc.Facts{InviteUser: userB, IdentityUser: userA, IdentityUserMember: true}), oidc.Decision{Reason: oidc.ReasonIdentityTaken}},
		{"accept for someone new with a known identity", accept(oidc.Facts{IdentityUser: userA}), oidc.Decision{Reason: oidc.ReasonIdentityTaken}},
		{"accept as a user linked elsewhere", accept(oidc.Facts{InviteUser: userB, InviteUserLinked: true}), oidc.Decision{Reason: oidc.ReasonAlreadyLinked}},
		{"accept as a member", accept(oidc.Facts{InviteUser: userB, InviteUserMember: true}), oidc.Decision{Reason: "already_member"}},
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
		Purpose: rapid.SampledFrom([]string{oidc.PurposeSignIn, oidc.PurposeLink, oidc.PurposeAcceptInvite, "other"}).Draw(t, "purpose"),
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
		InviteRefusal:      rapid.SampledFrom([]string{"", "", "invite_not_found", "invite_accepted", "invite_revoked", "invite_expired"}).Draw(t, "invite refusal"),
		InviteUser:         user.Draw(t, "invite user"),
		InviteUserMember:   rapid.Bool().Draw(t, "invite user member"),
		InviteUserLinked:   rapid.Bool().Draw(t, "invite user linked"),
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
// is refused whatever else holds (as oidc_not_allowed unless the purpose or mode refuses it first); a
// blocked person never gets in by a sign-in (accepting an invite lifts the block); only a sign-in or an
// invite accepted in oidc mode leads to a session, and a refusal names no user, links nothing and says
// why. An existing user who is no member is never linked or joined by email: only a valid invite token
// links them, whatever email the provider sends, and only to the invited user
// (docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md).
func TestDecideProperties(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		f := facts(rt)
		d := oidc.Decide(f)
		session := d.Action == oidc.SignIn || d.Action == oidc.Join || d.Action == oidc.AcceptInvite
		// The purpose and mode are checked first: a sign-in in password mode is refused as that.
		modeFits := f.Purpose == oidc.PurposeLink || ((f.Purpose == oidc.PurposeSignIn || f.Purpose == oidc.PurposeAcceptInvite) && f.Mode == oidc.ModeOIDC)
		switch {
		case !f.Claims.EmailVerified && d.Action != oidc.Refuse:
			rt.Fatalf("an unverified email: %+v", d)
		case !allowedDomain(f) && d.Action != oidc.Refuse,
			!allowedDomain(f) && modeFits && d.Reason != oidc.ReasonNotAllowed:
			rt.Fatalf("a domain not allowed (%s, %v): %+v", f.Claims.Email, f.AllowedDomains, d)
		case f.Blocked && f.Purpose == oidc.PurposeSignIn && d.Action != oidc.Refuse:
			rt.Fatalf("blocked: %+v", d)
		case session && (f.Purpose == oidc.PurposeLink || f.Mode != oidc.ModeOIDC):
			rt.Fatalf("a session for purpose %s in mode %s: %+v", f.Purpose, f.Mode, d)
		case d.Action == oidc.Link && (f.Purpose != oidc.PurposeLink || d.User != f.SignedIn || d.User == uuid.Nil):
			rt.Fatalf("a link of someone other than the signed-in person: %+v", d)
		case d.Action == oidc.Refuse && (d.User != uuid.Nil || d.LinkIdentity || d.Reason == "" || d.Why == ""):
			rt.Fatalf("a refusal that names a user, links or says nothing: %+v", d)
		case d.LinkIdentity && f.IdentityUser != uuid.Nil:
			rt.Fatalf("links an identity that is linked already: %+v", d)
		case d.Action == oidc.SignIn && f.IdentityUser != uuid.Nil && d.User != f.IdentityUser:
			rt.Fatalf("a known identity signs in someone else: %+v", d)
		case d.Action == oidc.Join && d.User != uuid.Nil && d.User != f.IdentityUser:
			rt.Fatalf("an existing user joins by email: %+v", d)
		case d.Action == oidc.SignIn && d.User != f.IdentityUser && (d.User != f.EmailUser || !f.EmailUserMember):
			rt.Fatalf("someone who is no member is signed in by email: %+v", d)
		case (d.Action == oidc.AcceptInvite) != (f.Purpose == oidc.PurposeAcceptInvite && session):
			rt.Fatalf("an invite accepted without purpose accept_invite: %+v", d)
		case d.Action == oidc.AcceptInvite && (f.InviteRefusal != "" || d.User != f.InviteUser):
			rt.Fatalf("an invite accepted without a valid token, or for someone other than the invitee: %+v", d)
		case f.Purpose == oidc.PurposeAcceptInvite && f.InviteRefusal != "" && modeFits && allowedDomain(f) && f.Claims.EmailVerified && d.Reason != f.InviteRefusal:
			rt.Fatalf("an invalid token refused as %q, want %q", d.Reason, f.InviteRefusal)
		}
	})
}

// R-4.5.27: the outcomes the decision leaves unchanged for people the CRM does not hold by email alone:
// a newcomer whose email has no user joins, a member signs in, a linked identity signs its user in or
// has them join; and every other existing user found by email who is no member is told to use their
// invite's link, whatever an invite here says.
func TestDecideKeepsNewcomersAndMembers(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		f := facts(rt)
		f.Purpose, f.Mode, f.Blocked = oidc.PurposeSignIn, oidc.ModeOIDC, false
		f.Claims.EmailVerified, f.AllowedDomains = true, nil
		d := oidc.Decide(f)
		var want oidc.Decision
		switch {
		case f.IdentityUser != uuid.Nil:
			want = oidc.Decision{Action: oidc.Join, User: f.IdentityUser}
			if f.IdentityUserMember {
				want.Action = oidc.SignIn
			}
		case f.EmailUser == uuid.Nil:
			want = oidc.Decision{Action: oidc.Join, LinkIdentity: true}
		case f.EmailUserLinked:
			want = oidc.Decision{Reason: oidc.ReasonNotAllowed}
		case f.EmailUserMember:
			want = oidc.Decision{Action: oidc.SignIn, User: f.EmailUser, LinkIdentity: true}
		default:
			want = oidc.Decision{Reason: oidc.ReasonInviteLinkNeeded}
		}
		d.Why = ""
		if d != want {
			rt.Fatalf("%+v: %+v, want %+v", f, d, want)
		}
	})
}
