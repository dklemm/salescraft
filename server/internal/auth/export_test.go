package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// DummyPassword is the password dummyHash hashes.
const DummyPassword = dummyPassword

// RunPasswordSet runs password.set directly, past SetPassword's checks, for the tests of the command's
// own refusals.
func (s *Service) RunPasswordSet(ctx context.Context, actor *command.Actor, tokenID uuid.UUID, hash string) error {
	_, err := run[sessionOutput](ctx, s, actor, "password.set", passwordSetInput{TokenID: tokenID, PasswordHash: hash})
	return err
}

// RunInviteAcceptAsNewUser runs invite.accept directly as a new user with this id, past AcceptInvite's
// lookup of the email, as when the email got an account between the lookup and the command.
func (s *Service) RunInviteAcceptAsNewUser(ctx context.Context, actor *command.Actor, inviteID, userID uuid.UUID, hash string) error {
	_, err := run[sessionOutput](ctx, s, actor, "invite.accept", acceptInput{InviteID: inviteID, UserID: userID, NewUser: true, PasswordHash: hash})
	return err
}

// RunInviteAcceptAsExistingUser runs invite.accept directly as the existing user with this id, setting
// this password hash, past AcceptInvite's lookup, as when the user had no password at the lookup.
func (s *Service) RunInviteAcceptAsExistingUser(ctx context.Context, actor *command.Actor, inviteID, userID uuid.UUID, hash string) error {
	_, err := run[sessionOutput](ctx, s, actor, "invite.accept", acceptInput{InviteID: inviteID, UserID: userID, PasswordHash: hash})
	return err
}

// RunInviteAcceptWithProvider runs invite.accept's provider form directly as a new user with this id,
// linking the identity, past the flow's decision, as when the workspace was switched to passwords
// between the callback's decision and the command.
func (s *Service) RunInviteAcceptWithProvider(ctx context.Context, actor *command.Actor, inviteID, userID uuid.UUID, issuer, subject string) error {
	_, err := run[sessionOutput](ctx, s, actor, "invite.accept", acceptInput{
		InviteID: inviteID, UserID: userID, NewUser: true, Name: "Pat Provider", Method: MethodOIDC, Issuer: issuer, Subject: subject,
	})
	return err
}

// HoldHashSlots takes every hashing slot, as a burst of sign-ins would, until release is called.
func (s *Service) HoldHashSlots() (release func()) {
	for range cap(s.hashSlots) {
		s.hashSlots <- struct{}{}
	}
	return func() {
		for range cap(s.hashSlots) {
			<-s.hashSlots
		}
	}
}

// RunPasswordSessionCreate runs session.create with method password directly, past Login's checks, as
// when the workspace was switched to oidc between them.
func (s *Service) RunPasswordSessionCreate(ctx context.Context, actor *command.Actor) error {
	_, err := run[sessionOutput](ctx, s, actor, "session.create", sessionCreateInput{Method: MethodPassword})
	return err
}

// RunResetRequest runs password_reset.request directly, past RequestReset's checks.
func (s *Service) RunResetRequest(ctx context.Context, actor *command.Actor) error {
	_, err := run[resetRequestOutput](ctx, s, actor, "password_reset.request", resetRequestInput{})
	return err
}
