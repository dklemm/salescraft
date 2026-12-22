package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The expected outcomes of linking an identity at a provider (docs/SPEC.md R-4.5.27).
var (
	// ErrIdentityTaken: the identity is linked to another user.
	ErrIdentityTaken = &command.Error{Kind: command.KindConflict, Code: "identity_taken", Detail: "this identity at the provider belongs to someone else here"}
	// ErrAlreadyLinked: the user is linked to another identity at this provider already.
	ErrAlreadyLinked = &command.Error{Kind: command.KindConflict, Code: "identity_already_linked", Detail: "you are linked to another identity at this provider"}
)

// insertIdentity links the user to the identity (issuer, subject). An identity that is theirs already
// changes nothing (R-4.5.27), as when two tabs finish a first sign-in together; another user's is
// ErrIdentityTaken.
func (s *Service) insertIdentity(ctx context.Context, q *db.Queries, userID uuid.UUID, issuer, subject string) error {
	inserted, err := q.InsertUserIdentity(ctx, db.InsertUserIdentityParams{Issuer: issuer, Subject: subject, UserID: userID, Now: s.now()})
	switch {
	case store.UniqueViolation(err, "user_identities_user_issuer"):
		return ErrAlreadyLinked
	case err != nil:
		return fmt.Errorf("link the identity: %w", err)
	case inserted == 1:
		return nil
	}
	owner, err := q.GetIdentityUser(ctx, db.GetIdentityUserParams{Issuer: issuer, Subject: subject})
	if err != nil {
		return fmt.Errorf("read the identity's user: %w", err)
	}
	if owner != userID {
		return ErrIdentityTaken
	}
	return nil
}

// identityLinkInput is the input of user_identity.link: the identity, which the event records (the
// subject is the only claim that reaches an event).
type identityLinkInput struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
}

type identityLinkOutput struct {
	UserID uuid.UUID `json:"userId"`
	Issuer string    `json:"issuer"`
}

// identityLink is user_identity.link, run as the signed-in person: their identity at the workspace's
// provider, verified by the provider a moment ago, becomes theirs.
func (s *Service) identityLink() command.Command {
	return command.Define(command.Info{Name: "user_identity.link", Permission: command.PermAccount, Summary: "Link an identity at the workspace's provider"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, in identityLinkInput) (identityLinkOutput, []command.EntityRef, error) {
			if err := s.insertIdentity(ctx, tx.Q, actor.ID, in.Issuer, in.Subject); err != nil {
				return identityLinkOutput{}, nil, err
			}
			return identityLinkOutput{UserID: actor.ID, Issuer: in.Issuer}, []command.EntityRef{{Type: "user", ID: actor.ID}}, nil
		})
}

// LinkIdentity links the signed-in person (actor) to their identity (issuer, subject) at the
// workspace's provider: ErrIdentityTaken when it is someone else's, ErrAlreadyLinked when they have
// another one at this issuer.
func (s *Service) LinkIdentity(ctx context.Context, actor *command.Actor, issuer, subject string) error {
	_, err := run[identityLinkOutput](ctx, s, actor, "user_identity.link", identityLinkInput{Issuer: issuer, Subject: subject})
	return err
}

// SignInWithProvider signs the user in to the workspace after its provider vouched for them: a
// session that ends ProviderSessionLifetime from now (R-4.5.29). With link, their identity (issuer,
// subject) is linked to them in the same transaction. A user who is no member of the workspace (any
// more) is command.ErrUnauthenticated.
func (s *Service) SignInWithProvider(ctx context.Context, ws, userID uuid.UUID, issuer, subject string, link bool) (SignedIn, error) {
	actor, member, err := s.actorFor(ctx, ws, userID)
	if err != nil {
		return SignedIn{}, err
	}
	if !member {
		return SignedIn{}, command.ErrUnauthenticated
	}
	out, err := run[sessionOutput](ctx, s, actor, "session.create", sessionCreateInput{Method: MethodOIDC, Issuer: issuer, Subject: subject, Link: link})
	if err != nil {
		return SignedIn{}, err
	}
	return s.signedIn(ctx, actor, &out)
}

// AllowSignInAttempt counts one sign-in attempt from the client address against the per-address
// sign-in limit (R-4.5.7), which signing in with a provider shares with passwords: ErrTooManyAttempts
// beyond it.
func (s *Service) AllowSignInAttempt(clientIP string) error {
	if !s.loginIP.take(clientIP) {
		return ErrTooManyAttempts
	}
	return nil
}
