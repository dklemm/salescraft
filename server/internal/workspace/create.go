package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// DefaultLocale is a new workspace's and a new user's locale (docs/SPEC.md §5.2).
const DefaultLocale = "en-US"

// MaxEmail is the longest email address accepted, in bytes (RFC 5321's path limit less the brackets).
const MaxEmail = 254

// slugPattern is a workspace slug, the subdomain (docs/SPEC.md §4.4; the database checks it too).
var slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// User is a user as the operator command shows them.
type User struct {
	ID     uuid.UUID `json:"id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Locale string    `json:"locale"`
	// HasPassword is false until the user has set a password.
	HasPassword bool `json:"hasPassword"`
}

// SetPasswordLinks issues the one-time link a new workspace's owner sets their password with. The auth
// package implements it (task foundation/05); until then crmd uses NoSetPasswordLinks.
type SetPasswordLinks interface {
	// SetPasswordLink returns a link for user to set their password, valid in workspace w. Whatever it
	// stores, it stores through tx, the transaction that creates the workspace, so a link exists only
	// for a workspace that does.
	SetPasswordLink(ctx context.Context, tx command.Tx, w *Workspace, user *User) (string, error)
}

// NoSetPasswordLinks issues no link: crmd before sign-in exists.
type NoSetPasswordLinks struct{}

// SetPasswordLink returns no link.
func (NoSetPasswordLinks) SetPasswordLink(context.Context, command.Tx, *Workspace, *User) (string, error) {
	return "", nil
}

// CreateInput is the input of the operator command workspace.create.
type CreateInput struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	OwnerEmail string `json:"ownerEmail"`
	// OwnerName is the owner's name when the user is new; an existing user keeps theirs.
	OwnerName string `json:"ownerName"`
}

// Validate refuses a malformed slug, a blank name or an owner email that is not a plain address.
func (in CreateInput) Validate() error {
	if !slugPattern.MatchString(in.Slug) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("slug %q is not lower-case letters, digits and hyphens, 1-63 characters, with no leading or trailing hyphen", in.Slug))
	}
	if err := checkName("the workspace name", in.Name, MaxWorkspaceName); err != nil {
		return err
	}
	if !validEmail(in.OwnerEmail) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%q is not an email address", in.OwnerEmail))
	}
	if len([]rune(strings.TrimSpace(in.OwnerName))) > MaxUserName {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the owner's name is longer than %d characters", MaxUserName))
	}
	return nil
}

// validEmail reports whether s is a plain email address (local@domain, no display name).
func validEmail(s string) bool {
	if len(s) > MaxEmail || strings.TrimSpace(s) != s {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Name == "" && addr.Address == s
}

// CreateOutput is what workspace.create returns.
type CreateOutput struct {
	Workspace  Workspace  `json:"workspace"`
	Owner      User       `json:"owner"`
	Membership Membership `json:"membership"`
	// NewUser is true when the owner's user was created by this command.
	NewUser bool `json:"newUser"`
	// SetPasswordLink is the owner's one-time link to set their password, when they have none yet and
	// a link could be issued. It is a secret: the event keeps the output without it.
	SetPasswordLink string `json:"setPasswordLink,omitempty"`
}

// EventResult is the output without the set-password link.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o CreateOutput) EventResult() any {
	o.SetPasswordLink = ""
	return o
}

// CreateCommand is the operator command workspace.create: it creates the actor's workspace (the
// system actor's Workspace is the new workspace's id), the owner's user unless one with that email
// exists, and the owner membership, in one transaction with one event, and issues the owner's
// set-password link through links. No adapter exposes it: only crmd runs it (Create).
func CreateCommand(links SetPasswordLinks) command.Command {
	return command.Define(command.Info{
		Name: "workspace.create", Permission: command.PermOperator,
		Summary: "Create a workspace with its first owner (crmd admin create-workspace)",
	}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateInput) (CreateOutput, []command.EntityRef, error) {
		return create(ctx, tx, actor, in, links)
	})
}

func create(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateInput, links SetPasswordLinks) (CreateOutput, []command.EntityRef, error) {
	if actor.Kind != command.ActorSystem {
		return CreateOutput{}, nil, command.ErrForbidden.WithDetail("workspaces are created by crmd admin create-workspace")
	}
	w, err := tx.Q.CreateWorkspace(ctx, db.CreateWorkspaceParams{
		ID: actor.Workspace, Slug: in.Slug, Name: strings.TrimSpace(in.Name), DefaultLocale: DefaultLocale,
	})
	if uniqueViolation(err, "workspaces_slug_key") {
		return CreateOutput{}, nil, ErrSlugTaken.WithDetail(fmt.Sprintf("a workspace with slug %q exists already", in.Slug))
	}
	if err != nil {
		return CreateOutput{}, nil, fmt.Errorf("create the workspace: %w", err)
	}
	u, isNew, err := userFor(ctx, tx.Q, in.OwnerEmail, strings.TrimSpace(in.OwnerName))
	if err != nil {
		return CreateOutput{}, nil, err
	}
	mid, err := uuid.NewV7()
	if err != nil {
		return CreateOutput{}, nil, fmt.Errorf("membership id: %w", err)
	}
	m, err := tx.Q.CreateMembership(ctx, db.CreateMembershipParams{
		WorkspaceID: w.ID, ID: mid, UserID: u.ID, Role: string(command.RoleOwner), AllLines: true,
	})
	if err != nil {
		return CreateOutput{}, nil, fmt.Errorf("create the owner membership: %w", err)
	}
	out := CreateOutput{Workspace: workspaceFrom(&w), Owner: userFrom(&u), Membership: membershipFrom(&m, nil), NewUser: isNew}
	if !out.Owner.HasPassword {
		if out.SetPasswordLink, err = links.SetPasswordLink(ctx, tx, &out.Workspace, &out.Owner); err != nil {
			return CreateOutput{}, nil, fmt.Errorf("issue the set-password link: %w", err)
		}
	}
	return out, []command.EntityRef{{Type: "workspace", ID: w.ID}, {Type: "user", ID: u.ID}, {Type: "membership", ID: m.ID}}, nil
}

// userFor returns the user with this email, creating them when there is none.
func userFor(ctx context.Context, q *db.Queries, email, name string) (db.User, bool, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return db.User{}, false, fmt.Errorf("user id: %w", err)
	}
	u, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: id, Email: email, Name: name, Locale: DefaultLocale})
	if err == nil {
		return u, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, false, fmt.Errorf("create the user: %w", err)
	}
	if u, err = q.GetUserByEmail(ctx, email); err != nil {
		return db.User{}, false, fmt.Errorf("read the user: %w", err)
	}
	return u, false, nil
}

func userFrom(u *db.User) User {
	return User{ID: u.ID, Email: u.Email, Name: u.Name, Locale: u.Locale, HasPassword: u.PasswordHash != nil}
}

// Create runs workspace.create as crmd itself (actor kind system) through the command layer: the
// workspace, the owner's user if new and the owner membership in one transaction with one event.
func Create(ctx context.Context, st *store.Store, links SetPasswordLinks, in CreateInput, opts ...command.LayerOption) (CreateOutput, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return CreateOutput{}, fmt.Errorf("workspace id: %w", err)
	}
	cmd := CreateCommand(links)
	layer := command.NewLayer(st, command.MustRegistry(cmd), opts...)
	res, err := layer.Run(ctx, &command.Actor{Kind: command.ActorSystem, Workspace: id}, cmd.Info().Name, in, command.Options{})
	if err != nil {
		return CreateOutput{}, fmt.Errorf("create workspace %q: %w", in.Slug, err)
	}
	out, ok := res.Output.(CreateOutput)
	if !ok {
		return CreateOutput{}, fmt.Errorf("create workspace %q: output is %T", in.Slug, res.Output)
	}
	return out, nil
}
