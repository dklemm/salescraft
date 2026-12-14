package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// SetLocaleInput is the input of user.set_locale: the language the person wants the web app and the
// emails sent to them in.
type SetLocaleInput struct {
	Locale string `json:"locale" enum:"en-US,en-GB,de-CH,de-DE,fr,es,it,sv,fi,nb,nl,da" doc:"One of the supported locales."`
}

// Validate refuses a locale that is not supported (the schema's enum says the same; this keeps callers
// that skip the schema, such as tests and later adapters, to it).
func (in SetLocaleInput) Validate() error {
	if !slices.Contains(i18n.Locales, in.Locale) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%q is not a supported locale", in.Locale))
	}
	return nil
}

// errUserGone: the actor's user does not exist, which a valid session rules out.
var errUserGone = errors.New("auth: the signed-in user does not exist")

// userSetLocale is user.set_locale (permission account: every person, for themselves; agents never).
// The user's locale is theirs in every workspace; the event is written in the workspace they made the
// change in.
var userSetLocale = command.Define(command.Info{
	Name: "user.set_locale", Permission: command.PermAccount,
	Summary:     "Choose your language",
	Description: "Sets the signed-in person's own locale: the language of the web app and of the emails sent to them, in every workspace.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in SetLocaleInput) (User, []command.EntityRef, error) {
	u, err := tx.Q.SetUserLocale(ctx, db.SetUserLocaleParams{ID: actor.ID, Locale: in.Locale})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, nil, errUserGone
	}
	if err != nil {
		return User{}, nil, fmt.Errorf("set the locale: %w", err)
	}
	return userFrom(&u), []command.EntityRef{{Type: "user", ID: u.ID}}, nil
})

// userFrom is a user as the API shows it.
func userFrom(u *db.User) User {
	return User{ID: u.ID, Email: u.Email, Name: u.Name, Locale: u.Locale}
}

// OpenInvites lists the workspace's invites that were neither accepted nor revoked, newest first,
// expired ones included (they can still be revoked). Only owners and admins (permission members) read
// them: anyone else is refused with command.ErrForbidden, as the command layer refuses their commands.
func (s *Service) OpenInvites(ctx context.Context, actor *command.Actor) ([]Invite, error) {
	if !command.Allowed(actor, command.PermMembers) {
		return nil, command.ErrForbidden
	}
	var invites []Invite
	err := s.cfg.Store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		rows, err := q.ListOpenInvites(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("list the invites: %w", err)
		}
		ids := make([]uuid.UUID, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		chosen, err := q.ListLinesOfInvites(ctx, db.ListLinesOfInvitesParams{WorkspaceID: actor.Workspace, InviteIds: ids})
		if err != nil {
			return fmt.Errorf("list the invites' lines: %w", err)
		}
		lines := map[uuid.UUID][]uuid.UUID{}
		for _, c := range chosen {
			lines[c.InviteID] = append(lines[c.InviteID], c.BusinessLineID)
		}
		invites = make([]Invite, len(rows))
		for i := range rows {
			invites[i] = inviteFrom(&rows[i], lines[rows[i].ID])
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	return invites, nil
}
