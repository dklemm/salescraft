package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/secret"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// InviteCreateInput is the input of invite.create: who, with which role, and which business lines
// (all, including lines created later, or a chosen set, none when empty).
type InviteCreateInput struct {
	Email    string       `json:"email" maxLength:"254" doc:"The invitee's email address; the invitation is sent there."`
	Role     command.Role `json:"role" enum:"owner,admin,member"`
	AllLines bool         `json:"allLines" doc:"Every business line, including lines created later. Owners and admins always have all lines."`
	Lines    []uuid.UUID  `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines, when allLines is false; none when empty (the member sees the shared people and organisations only)."`
}

// Validate refuses a malformed email, an unknown role, and access that is both all lines and a chosen
// set; owners and admins always have all lines.
func (in InviteCreateInput) Validate() error {
	switch {
	case !workspace.ValidEmail(in.Email):
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%q is not an email address", in.Email))
	case !in.Role.Valid():
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("role %q is not owner, admin or member", in.Role))
	case in.Role != command.RoleMember && !in.AllLines:
		return workspace.ErrAccessFixedForRole
	}
	if err := workspace.CheckMemberAccess(in.AllLines, in.Lines); err != nil {
		return fmt.Errorf("check the access: %w", err)
	}
	return nil
}

// BusinessLines are the lines the invite grants: the inviter must have access to each.
func (in InviteCreateInput) BusinessLines() []uuid.UUID { return in.Lines }

// Invite is an invite as the API shows it. Its token is never shown: it goes to the invitee by email.
type Invite struct {
	ID        uuid.UUID        `json:"id"`
	Email     string           `json:"email"`
	Role      command.Role     `json:"role" enum:"owner,admin,member"`
	Access    workspace.Access `json:"access"`
	CreatedAt time.Time        `json:"createdAt"`
	ExpiresAt time.Time        `json:"expiresAt"`
	// RevokedAt is set once the invite is revoked.
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

func inviteFrom(inv *db.Invite, lines []uuid.UUID) Invite {
	if lines == nil || inv.AllLines {
		lines = []uuid.UUID{}
	}
	return Invite{
		ID: inv.ID, Email: inv.Email, Role: command.Role(inv.Role),
		Access:    workspace.Access{AllLines: inv.AllLines, BusinessLines: lines},
		CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt, RevokedAt: inv.RevokedAt,
	}
}

// inviteCreate is invite.create (members permission: owners and admins): it stores the invite, lifts a
// block of the invitee in the workspace, and emails the invitee a link to accept it (in oidc mode, to
// accept it with the provider, or, for an email with no account, to sign in with the provider), in
// their locale (their own if they have an account, the workspace's otherwise). Only an owner invites
// an owner.
func inviteCreate(s *Service) command.Command {
	return command.Define(command.Info{
		Name: "invite.create", Permission: command.PermMembers,
		Summary: "Invite someone to the workspace",
		Description: "Emails the invitee a link to join with exactly this role and business-line access. The link works once and expires after 7 days. Only an owner can invite an owner. " +
			"In a workspace that signs in with its provider (mode oidc), an invitee who already has an account (in any workspace) gets the same one-time link, to accept with the provider. If their account has no identity at this provider yet, only that link joins them here; one already linked can also just sign in. " +
			"One with no account is asked to sign in with the provider at the workspace's address instead, with nothing to accept: they join on that sign-in, with this role and access while the invite is open. " +
			"An invite lets a removed (blocked) person back in.",
	}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in InviteCreateInput) (Invite, []command.EntityRef, error) {
		return s.createInvite(ctx, tx, actor, in)
	})
}

func (s *Service) createInvite(ctx context.Context, tx command.Tx, actor *command.Actor, in InviteCreateInput) (Invite, []command.EntityRef, error) {
	if in.Role == command.RoleOwner && !workspace.GivesOwnerRole(actor) {
		return Invite{}, nil, workspace.ErrOwnerRoleForbidden
	}
	var lines []uuid.UUID
	if !in.AllLines {
		var err error
		if lines, err = workspace.ChosenLines(ctx, tx, actor.Workspace, in.Lines); err != nil {
			return Invite{}, nil, err //nolint:wrapcheck // an expected outcome (*command.Error) or wrapped already
		}
	}
	member, err := tx.Q.IsMemberByEmail(ctx, db.IsMemberByEmailParams{WorkspaceID: actor.Workspace, Email: in.Email})
	if err != nil {
		return Invite{}, nil, fmt.Errorf("look up the invitee: %w", err)
	}
	if member {
		return Invite{}, nil, workspace.ErrAlreadyMember
	}
	// Inviting someone is the clearest sign of wanting them back: it lifts their block, in either mode
	// (docs/SPEC.md R-4.5.35). The event then names the user too, so their history shows the block
	// lifted, as membership.unblock's does.
	unblocked, err := tx.Q.UnblockMemberByEmail(ctx, db.UnblockMemberByEmailParams{WorkspaceID: actor.Workspace, Email: in.Email})
	if err != nil {
		return Invite{}, nil, fmt.Errorf("lift the invitee's block: %w", err)
	}
	token, hash := secret.New("")
	id, err := uuid.NewV7()
	if err != nil {
		return Invite{}, nil, fmt.Errorf("invite id: %w", err)
	}
	now := s.now()
	inv, err := tx.Q.InsertInvite(ctx, db.InsertInviteParams{
		WorkspaceID: actor.Workspace, ID: id, Email: in.Email, Role: string(in.Role), AllLines: in.AllLines,
		TokenHash: hash, InvitedBy: actor.ID, CreatedAt: now, ExpiresAt: now.Add(InviteLifetime),
	})
	if err != nil {
		return Invite{}, nil, fmt.Errorf("store the invite: %w", err)
	}
	if len(lines) > 0 {
		if err := tx.Q.InsertInviteLines(ctx, db.InsertInviteLinesParams{WorkspaceID: actor.Workspace, InviteID: id, Lines: lines}); err != nil {
			return Invite{}, nil, fmt.Errorf("store the invite's lines: %w", err)
		}
	}
	if err := s.sendInvite(ctx, tx.Q, actor, &inv, token); err != nil {
		return Invite{}, nil, err
	}
	refs := []command.EntityRef{{Type: "invite", ID: inv.ID}}
	for _, user := range unblocked {
		refs = append(refs, command.EntityRef{Type: "user", ID: user})
	}
	return inviteFrom(&inv, lines), refs, nil
}

// sendInvite emails the invite's link to the invitee, in their locale. In a workspace that signs in
// with its provider the email names the provider. An invitee who has an account gets the accept link:
// only its token links the provider's identity to them and makes them a member (R-4.5.27; their
// account could belong to other workspaces, whose people this workspace's provider must not take
// over by email). One with no account gets the workspace's address, without the token, and the
// invite waits for their sign-in (membership.join, R-4.5.35).
func (s *Service) sendInvite(ctx context.Context, q *db.Queries, actor *command.Actor, inv *db.Invite, token string) error {
	w, err := q.GetWorkspace(ctx, actor.Workspace)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	locale, body := w.DefaultLocale, i18n.InviteBody
	invitee, err := q.GetUserByEmail(ctx, inv.Email)
	account := err == nil
	switch {
	case account:
		locale = invitee.Locale
		if invitee.PasswordHash != nil {
			body = i18n.InviteBodyAccount // they accept with the password they have (R-4.5.13)
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("read the invitee: %w", err)
	}
	link := s.cfg.Origins.Link(w.Slug, AcceptInvitePath, token)
	var provider string
	if w.SignInMode == ModeOIDC {
		// A workspace in oidc mode has a provider: the switch needs one, and it cannot be removed then.
		p, perr := q.GetOIDCProvider(ctx, w.ID)
		if perr != nil {
			return fmt.Errorf("read the provider: %w", perr)
		}
		body, provider = i18n.InviteBodyOIDCAccount, p.DisplayName
		if !account {
			body, link = i18n.InviteBodyOIDC, s.cfg.Origins.Origin(w.Slug)
		}
	}
	inviter := w.Name
	by, err := q.GetUser(ctx, actor.ID)
	switch {
	case err == nil:
		inviter = cmpOr(by.Name, by.Email)
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("read the inviter: %w", err)
	}
	vars := map[string]string{"inviter": inviter, "workspace": w.Name, "link": link, "provider": provider}
	msg, err := render(locale, i18n.InviteSubject, body, vars)
	if err != nil {
		return err
	}
	msg.To = inv.Email
	if err := s.cfg.Mailer.Send(ctx, msg); err != nil {
		return fmt.Errorf("send the invite: %w", err)
	}
	return nil
}

// cmpOr is the first non-blank string.
func cmpOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// render is an email from its subject and body messages. The subject is one header line: control
// characters a name brought into it (a line break in a person's or the workspace's name) become
// spaces, so such a name never stops the email from being sent.
func render(locale, subjectKey, bodyKey string, vars map[string]string) (Message, error) {
	subject, err := i18n.Render(locale, subjectKey, vars)
	if err != nil {
		return Message{}, fmt.Errorf("render the email: %w", err)
	}
	body, err := i18n.Render(locale, bodyKey, vars)
	if err != nil {
		return Message{}, fmt.Errorf("render the email: %w", err)
	}
	return Message{Subject: headerText(subject), Body: body}, nil
}

// headerText is s with every control character replaced by a space: text fit for one header line.
func headerText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// InviteRevokeInput is the input of invite.revoke.
type InviteRevokeInput struct {
	InviteID uuid.UUID `json:"inviteId"`
}

// inviteRevoke is invite.revoke (members permission): the invite's link stops working. Only an owner
// revokes an invite to the owner role; an accepted invite cannot be revoked.
func inviteRevoke(s *Service) command.Command {
	return command.Define(command.Info{
		Name: "invite.revoke", Permission: command.PermMembers,
		Summary:     "Revoke an invite",
		Description: "The invitation link stops working. An accepted invite cannot be revoked; remove the membership instead.",
	}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in InviteRevokeInput) (Invite, []command.EntityRef, error) {
		return s.revokeInvite(ctx, tx, actor, in)
	})
}

func (s *Service) revokeInvite(ctx context.Context, tx command.Tx, actor *command.Actor, in InviteRevokeInput) (Invite, []command.EntityRef, error) {
	inv, err := tx.Q.LockInvite(ctx, db.LockInviteParams{WorkspaceID: actor.Workspace, ID: in.InviteID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Invite{}, nil, ErrInviteNotFound
	}
	if err != nil {
		return Invite{}, nil, fmt.Errorf("read the invite: %w", err)
	}
	switch {
	case command.Role(inv.Role) == command.RoleOwner && !workspace.GivesOwnerRole(actor):
		return Invite{}, nil, workspace.ErrOwnerRoleForbidden
	case inv.AcceptedAt != nil:
		return Invite{}, nil, ErrInviteAccepted
	case inv.RevokedAt != nil:
		return Invite{}, nil, ErrInviteRevoked
	}
	now := s.now()
	if err = tx.Q.RevokeInvite(ctx, db.RevokeInviteParams{WorkspaceID: actor.Workspace, ID: inv.ID, Now: &now}); err != nil {
		return Invite{}, nil, fmt.Errorf("revoke the invite: %w", err)
	}
	inv.RevokedAt = &now
	lines, err := tx.Q.ListInviteLines(ctx, db.ListInviteLinesParams{WorkspaceID: actor.Workspace, InviteID: inv.ID})
	if err != nil {
		return Invite{}, nil, fmt.Errorf("read the invite's lines: %w", err)
	}
	return inviteFrom(&inv, lines), []command.EntityRef{{Type: "invite", ID: inv.ID}}, nil
}

// pending refuses an invite that can no longer be accepted.
func pending(inv *db.Invite, now time.Time) error {
	switch {
	case inv.AcceptedAt != nil:
		return ErrInviteAccepted
	case inv.RevokedAt != nil:
		return ErrInviteRevoked
	case !now.Before(inv.ExpiresAt):
		return ErrInviteExpired
	}
	return nil
}

// MaxNameLength is the longest name a person gives themselves, in characters.
const MaxNameLength = workspace.MaxUserName

// AcceptInvite accepts the invite with this token in the workspace and signs the invitee in: it
// creates their user if they are new and sets the password they chose (12 to 128 characters), or, if
// they have an account with a password already, checks that password instead; then it creates the
// membership with exactly the invite's role and line access. The token works once, until the invite
// expires or is revoked; an invite of another workspace is not found here. Checking an existing
// account's password counts against the sign-in limits as Login does (R-4.5.7): per client address
// every check, per email the failed ones; beyond them it answers ErrTooManyAttempts without checking.
// In a workspace in oidc mode it is ErrPasswordSignInDisabled.
func (s *Service) AcceptInvite(ctx context.Context, ws uuid.UUID, token, password, name, clientIP string) (SignedIn, error) {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > MaxNameLength {
		return SignedIn{}, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the name is longer than %d characters", MaxNameLength))
	}
	if err := s.passwordsAllowed(ctx, ws); err != nil {
		return SignedIn{}, err
	}
	inv, err := s.InviteByToken(ctx, ws, token)
	if err != nil {
		return SignedIn{}, err
	}
	u, found, err := s.userByEmail(ctx, inv.Email)
	if err != nil {
		return SignedIn{}, err
	}
	in := acceptInput{InviteID: inv.ID, UserID: u.ID, Name: strings.TrimSpace(name), NewUser: !found}
	if found && u.PasswordHash != nil {
		err = s.checkInvitee(ctx, &u, password, clientIP)
		if err != nil {
			return SignedIn{}, err
		}
	} else {
		if err = CheckPasswordLength(password); err != nil {
			return SignedIn{}, command.Invalid(command.CodeInvalidInput, err.Error())
		}
		if in.PasswordHash, err = s.hashPassword(ctx, password); err != nil {
			return SignedIn{}, err
		}
	}
	return s.runAccept(ctx, ws, &inv, &in)
}

// runAccept runs invite.accept as the invitee (a new user id when in.NewUser) with the invite's role,
// and signs them in: the one way both forms of AcceptInvite turn an accepted invite into a session.
func (s *Service) runAccept(ctx context.Context, ws uuid.UUID, inv *db.Invite, in *acceptInput) (SignedIn, error) {
	if in.NewUser {
		var err error
		if in.UserID, err = uuid.NewV7(); err != nil {
			return SignedIn{}, fmt.Errorf("auth: user id: %w", err)
		}
	}
	actor := &command.Actor{Kind: command.ActorUser, ID: in.UserID, Workspace: ws, Role: command.Role(inv.Role), Lines: command.AllLines()}
	out, err := run[sessionOutput](ctx, s, actor, "invite.accept", *in)
	if err != nil {
		return SignedIn{}, err
	}
	if actor, err = workspace.ActorFor(ctx, s.cfg.Store, ws, in.UserID); err != nil {
		return SignedIn{}, fmt.Errorf("auth: %w", err)
	}
	return s.signedIn(ctx, actor, &out)
}

// checkInvitee checks an existing account's password on accepting an invite, under the sign-in
// limits: the per-email attempt is taken before the check and given back unless the password was
// wrong, as in Login.
func (s *Service) checkInvitee(ctx context.Context, u *db.User, password, clientIP string) error {
	key := normalEmail(u.Email)
	if !s.loginEmail.take(key) {
		return ErrTooManyAttempts
	}
	if !s.loginIP.take(clientIP) {
		s.loginEmail.giveBack(key)
		return ErrTooManyAttempts
	}
	err := s.verifyInvitee(ctx, u, password)
	if !errors.Is(err, ErrInvalidCredentials) {
		s.loginEmail.giveBack(key) // only wrong passwords stay counted
	}
	return err
}

func (s *Service) verifyInvitee(ctx context.Context, u *db.User, password string) error {
	ok, err := s.verifyPassword(ctx, *u.PasswordHash, password)
	if expected, isExpected := errors.AsType[*command.Error](err); isExpected {
		return expected // no hashing slot free
	}
	if err != nil {
		return fmt.Errorf("auth: check the password of user %s: %w", u.ID, err)
	}
	if !ok {
		return ErrInvalidCredentials
	}
	return nil
}

// InviteByToken is the pending invite with this token in the workspace: ErrInviteNotFound for a token
// of no invite here, ErrInviteAccepted, ErrInviteRevoked or ErrInviteExpired for one that cannot be
// accepted any more (R-4.5.11).
func (s *Service) InviteByToken(ctx context.Context, ws uuid.UUID, token string) (db.Invite, error) {
	hash, ok := ParseToken(token)
	if !ok {
		return db.Invite{}, ErrInviteNotFound
	}
	var inv db.Invite
	err := s.cfg.Store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		inv, err = q.GetInviteByToken(ctx, db.GetInviteByTokenParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteNotFound
		}
		if err != nil {
			return fmt.Errorf("read the invite: %w", err)
		}
		return nil
	})
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return db.Invite{}, expected
	}
	if err != nil {
		return db.Invite{}, fmt.Errorf("auth: %w", err)
	}
	if err := pending(&inv, s.now()); err != nil {
		return db.Invite{}, err
	}
	return inv, nil
}

// acceptInput is the input of invite.accept. The password hash stays out of the event. Method
// MethodOIDC is its form with the workspace's provider: no password, and the identity (Issuer,
// Subject) the provider vouched for is linked to the invitee; empty is the form with a password.
type acceptInput struct {
	InviteID     uuid.UUID `json:"inviteId"`
	UserID       uuid.UUID `json:"userId"`
	NewUser      bool      `json:"newUser"`
	Name         string    `json:"name"`
	PasswordHash string    `json:"passwordHash"`
	Method       string    `json:"method,omitempty"`
	Issuer       string    `json:"issuer,omitempty"`
	Subject      string    `json:"subject,omitempty"`
}

// EventArguments keeps the hash out of the event log; with the provider it records the identity
// linked, as user_identity.link does (the subject is the only claim that reaches an event).
func (in acceptInput) EventArguments() any { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return struct {
		InviteID uuid.UUID `json:"inviteId"`
		UserID   uuid.UUID `json:"userId"`
		NewUser  bool      `json:"newUser"`
		Method   string    `json:"method,omitempty"`
		Issuer   string    `json:"issuer,omitempty"`
		Subject  string    `json:"subject,omitempty"`
	}{in.InviteID, in.UserID, in.NewUser, in.Method, in.Issuer, in.Subject}
}

// AcceptInviteWithProvider accepts the invite with this token in a workspace in oidc mode for the
// person its provider just vouched for (the identity issuer, subject; their name from the ID token),
// and signs them in (docs/SPEC.md R-4.5.27): the token is the proof, so the provider's email need not
// be the invite's. The invitee is the user with the invite's email, made (with the name and the
// workspace's locale) when there is none; the identity is linked to them, and they become a member
// with exactly the invite's role and line access, all in invite.accept's one transaction, whose
// session is a provider's (R-4.5.29). The token's refusals are AcceptInvite's (R-4.5.11); another
// user's identity is ErrIdentityTaken, an invitee linked to another identity at the issuer
// ErrAlreadyLinked, a workspace in password mode ErrPasswordMode.
func (s *Service) AcceptInviteWithProvider(ctx context.Context, ws uuid.UUID, token, issuer, subject, name string) (SignedIn, error) {
	inv, err := s.InviteByToken(ctx, ws, token)
	if err != nil {
		return SignedIn{}, err
	}
	u, found, err := s.userByEmail(ctx, inv.Email)
	if err != nil {
		return SignedIn{}, err
	}
	in := acceptInput{InviteID: inv.ID, UserID: u.ID, NewUser: !found, Name: name, Method: MethodOIDC, Issuer: issuer, Subject: subject}
	return s.runAccept(ctx, ws, &inv, &in)
}

// inviteAccept is invite.accept, run as the invitee: the user (if new) with their password, or with
// the provider their identity linked, the membership with the invite's role and lines, the invite
// marked accepted, and a session.
func (s *Service) inviteAccept() command.Command {
	return command.Define(command.Info{Name: "invite.accept", Permission: command.PermAccount, Summary: "Accept an invite"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, in acceptInput) (sessionOutput, []command.EntityRef, error) {
			return s.acceptInvite(ctx, tx, actor, &in)
		})
}

func (s *Service) acceptInvite(ctx context.Context, tx command.Tx, actor *command.Actor, in *acceptInput) (sessionOutput, []command.EntityRef, error) {
	if err := acceptModeTx(ctx, tx.Q, actor.Workspace, in.Method); err != nil {
		return sessionOutput{}, nil, err
	}
	inv, err := tx.Q.LockInvite(ctx, db.LockInviteParams{WorkspaceID: actor.Workspace, ID: in.InviteID})
	if err != nil {
		return sessionOutput{}, nil, fmt.Errorf("read the invite: %w", err)
	}
	now := s.now()
	if perr := pending(&inv, now); perr != nil {
		return sessionOutput{}, nil, perr // accepted or revoked meanwhile
	}
	if uerr := acceptingUser(ctx, tx, actor, in, inv.Email); uerr != nil {
		return sessionOutput{}, nil, uerr
	}
	method := MethodPassword
	if in.Method == MethodOIDC {
		method = MethodOIDC
		if lerr := s.insertIdentity(ctx, tx.Q, in.UserID, in.Issuer, in.Subject); lerr != nil {
			return sessionOutput{}, nil, lerr
		}
	}
	lines, err := tx.Q.ListInviteLines(ctx, db.ListInviteLinesParams{WorkspaceID: actor.Workspace, InviteID: inv.ID})
	if err != nil {
		return sessionOutput{}, nil, fmt.Errorf("read the invite's lines: %w", err)
	}
	m, err := workspace.Join(ctx, tx, actor.Workspace, in.UserID, command.Role(inv.Role), workspace.Access{AllLines: inv.AllLines, BusinessLines: lines})
	if err != nil {
		return sessionOutput{}, nil, err //nolint:wrapcheck // an expected outcome (*command.Error) or wrapped already
	}
	if err = tx.Q.AcceptInvite(ctx, db.AcceptInviteParams{WorkspaceID: actor.Workspace, ID: inv.ID, Now: &now, UserID: &in.UserID}); err != nil {
		return sessionOutput{}, nil, fmt.Errorf("mark the invite accepted: %w", err)
	}
	out, err := s.newSession(ctx, tx.Q, in.UserID, actor.Workspace, method)
	if err != nil {
		return sessionOutput{}, nil, err
	}
	return out, []command.EntityRef{
		{Type: "invite", ID: inv.ID}, {Type: "user", ID: in.UserID}, {Type: "membership", ID: m.ID}, {Type: "session", ID: out.SessionID},
	}, nil
}

// acceptingUser creates the invitee's user (with no password when they accept with the provider), or
// sets the password of one who had none; with the provider it gives one without a name the name the
// provider sent, as membership.join does.
func acceptingUser(ctx context.Context, tx command.Tx, actor *command.Actor, in *acceptInput, email string) error {
	if in.NewUser {
		w, err := tx.Q.GetWorkspace(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		hash := &in.PasswordHash
		if in.Method == MethodOIDC {
			hash = nil
		}
		_, err = tx.Q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: in.UserID, Email: email, Name: in.Name, PasswordHash: hash, Locale: w.DefaultLocale})
		if errors.Is(err, pgx.ErrNoRows) {
			return command.ErrConflict // the email got an account meanwhile: accepting again uses it
		}
		if err != nil {
			return fmt.Errorf("create the user: %w", err)
		}
		return nil
	}
	if in.Method == MethodOIDC {
		return setNameIfBlank(ctx, tx, in)
	}
	if in.PasswordHash == "" {
		return nil // an existing user who signed in with their password
	}
	n, err := tx.Q.SetFirstUserPassword(ctx, db.SetFirstUserPasswordParams{ID: in.UserID, PasswordHash: &in.PasswordHash})
	if err != nil {
		return fmt.Errorf("set the password: %w", err)
	}
	if n == 0 {
		return command.ErrConflict // the user set a password meanwhile: accepting again uses it
	}
	return setNameIfBlank(ctx, tx, in)
}

// setNameIfBlank gives the invitee the name they gave, or the provider sent, if they have none.
func setNameIfBlank(ctx context.Context, tx command.Tx, in *acceptInput) error {
	if in.Name == "" {
		return nil
	}
	if err := tx.Q.SetUserNameIfBlank(ctx, db.SetUserNameIfBlankParams{ID: in.UserID, Name: in.Name}); err != nil {
		return fmt.Errorf("set the name: %w", err)
	}
	return nil
}
