package oidc

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The purposes of a sign-in flow with the workspace's provider (POST /v1/auth/oidc/start).
const (
	// PurposeSignIn signs in, joining the workspace first when the person is no member yet.
	PurposeSignIn = "signin"
	// PurposeLink links the signed-in person to their identity at the provider (how an owner gets
	// ready to switch the workspace to the provider).
	PurposeLink = "link"
)

// Why a sign-in or a link is refused: the error the callback sends the browser to the app with
// (docs/SPEC.md R-4.5.28).
const (
	// ReasonPasswordMode: purpose signin while the workspace signs in with passwords.
	ReasonPasswordMode = "password_mode"
	// ReasonNotAllowed: no verified email, an email whose domain is not allowed, or an email whose user
	// is linked to another identity at this provider.
	ReasonNotAllowed = "oidc_not_allowed"
	// ReasonBlocked: the person was removed from the workspace and not let back in (R-4.5.34).
	ReasonBlocked = "oidc_blocked"
	// ReasonIdentityTaken: purpose link, and the identity is someone else's.
	ReasonIdentityTaken = "identity_taken"
	// ReasonAlreadyLinked: purpose link, and the signed-in person has another identity at this provider.
	ReasonAlreadyLinked = "identity_already_linked"
	// ReasonFailed: the flow itself failed: a state that does not match, a refusal by the provider, an
	// invalid ID token.
	ReasonFailed = "oidc_failed"
	// ReasonUnavailable: the provider could not be reached, or its client secret no longer opens.
	ReasonUnavailable = "oidc_unavailable"
)

// Claims are what the decision reads of a verified ID token: the subject, the email (lower case,
// without surrounding spaces) and whether the provider verified it (OpenID Connect Core 1.0 §5.1).
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// Facts are what the CRM knows about the person a provider vouched for, read for one decision.
type Facts struct {
	// Purpose is PurposeSignIn or PurposeLink; Mode the workspace's sign-in mode.
	Purpose string
	Mode    string
	Claims  Claims
	// AllowedDomains are the provider's allowed email domains (normalised as stored); none: any.
	AllowedDomains []string
	// Blocked: the person the sign-in would let in (the identity's user, else the email's) was removed
	// from the workspace and not let back in (R-4.5.34; read for purpose signin only).
	Blocked bool
	// IdentityUser is the user the identity (issuer, subject) is linked to; uuid.Nil when none.
	// IdentityUserMember: that user is a member of the workspace.
	IdentityUser       uuid.UUID
	IdentityUserMember bool
	// EmailUser is the user with the claims' email; uuid.Nil when none. EmailUserMember: they are a
	// member of the workspace; EmailUserLinked: they are linked to another identity at this issuer.
	EmailUser       uuid.UUID
	EmailUserMember bool
	EmailUserLinked bool
	// Invited: an open invite to the workspace is for the claims' email (read only for an EmailUser
	// who is no member).
	Invited bool
	// SignedIn is the person whose session started a link (purpose link); SignedInLinked: they are
	// linked to another identity at this issuer.
	SignedIn       uuid.UUID
	SignedInLinked bool
}

// Action is what a decision does.
type Action int

// The actions of a decision.
const (
	// Refuse: no session, no change; Reason says why.
	Refuse Action = iota
	// SignIn signs User in.
	SignIn
	// Join makes User (a new user when uuid.Nil) a member of the workspace (membership.join), then
	// signs them in.
	Join
	// Link links the identity to the signed-in User (purpose link); no session is made.
	Link
)

// Decision is the outcome of a provider's sign-in.
type Decision struct {
	Action Action
	// User is who signs in, joins or is linked; uuid.Nil for someone new who joins.
	User uuid.UUID
	// LinkIdentity: the identity is linked to User as part of the action (it is not yet).
	LinkIdentity bool
	// Reason is the refusal's code (Refuse only); Why says it for the log, without personal data.
	Reason string
	Why    string
}

func refuse(reason, why string) Decision { return Decision{Action: Refuse, Reason: reason, Why: why} }

// Decide is who gets in (docs/SPEC.md R-4.5.27; docs/proposals/auth.md §3.3 items 3 and 4), from the
// facts alone. Purpose signin works only in oidc mode. The email must be verified, and its domain one
// of the allowed ones when there are any, whatever else holds. A blocked person is refused (R-4.5.34). A known
// identity signs in its user (who joins first if they are no member); otherwise the member with the
// verified email gets the identity linked; a user with it who is no member joins (and is linked) only
// with an open invite here: a user of other workspaces joins by email only when this workspace invited
// that email. The invite comes from the admins who set up the provider and need not be accepted, so it
// is no proof of the mailbox; membership.join checks it again in its own transaction (assumed
// 2026-12-22, not confirmed; docs/assumptions/auth.md#a19). Someone new joins.
// Purpose link, in either mode, links the identity to the signed-in person unless it is someone
// else's, or they have another one at this provider.
func Decide(f *Facts) Decision {
	if f.Purpose != PurposeSignIn && f.Purpose != PurposeLink {
		return refuse(ReasonFailed, "an unknown purpose")
	}
	if f.Purpose == PurposeSignIn && f.Mode != ModeOIDC {
		return refuse(ReasonPasswordMode, "the workspace signs in with passwords")
	}
	if why := emailRefusal(&f.Claims, f.AllowedDomains); why != "" {
		return refuse(ReasonNotAllowed, why)
	}
	if f.Blocked {
		return refuse(ReasonBlocked, "the person was removed from the workspace")
	}
	if f.Purpose == PurposeLink {
		return decideLink(f)
	}
	switch {
	case f.IdentityUser != uuid.Nil && f.IdentityUserMember:
		return Decision{Action: SignIn, User: f.IdentityUser}
	case f.IdentityUser != uuid.Nil:
		return Decision{Action: Join, User: f.IdentityUser}
	case f.EmailUser != uuid.Nil && f.EmailUserLinked:
		return refuse(ReasonNotAllowed, "the email's user is linked to another identity at this provider")
	case f.EmailUser != uuid.Nil && f.EmailUserMember:
		return Decision{Action: SignIn, User: f.EmailUser, LinkIdentity: true}
	case f.EmailUser != uuid.Nil && !f.Invited:
		return refuse(ReasonNotAllowed, "the email's user is no member here and has no open invite")
	case f.EmailUser != uuid.Nil:
		return Decision{Action: Join, User: f.EmailUser, LinkIdentity: true}
	}
	return Decision{Action: Join, LinkIdentity: true}
}

func decideLink(f *Facts) Decision {
	switch {
	case f.SignedIn == uuid.Nil:
		return refuse(ReasonFailed, "a link without a signed-in person")
	case f.IdentityUser == f.SignedIn:
		return Decision{Action: Link, User: f.SignedIn} // linked already: nothing changes
	case f.IdentityUser != uuid.Nil:
		return refuse(ReasonIdentityTaken, "the identity is linked to someone else")
	case f.SignedInLinked:
		return refuse(ReasonAlreadyLinked, "the signed-in person is linked to another identity at this provider")
	}
	return Decision{Action: Link, User: f.SignedIn, LinkIdentity: true}
}

// emailRefusal says why the claims' email does not let the person in, or "": it must be an email
// address the provider verified, of an allowed domain when there are any (compared as they are
// stored: contact.NormaliseDomain).
func emailRefusal(c *Claims, allowed []string) string {
	switch {
	case !c.EmailVerified:
		return "the provider did not verify the email"
	case !workspace.ValidEmail(c.Email):
		return "the provider sent no email address"
	case len(allowed) == 0:
		return ""
	}
	domain, err := contact.NormaliseDomain(c.Email[strings.LastIndexByte(c.Email, '@')+1:])
	if err != nil || !slices.Contains(allowed, domain) {
		return "the email's domain is not allowed"
	}
	return ""
}
