package capture

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxTokenName is the longest name of a capture token, in characters.
const MaxTokenName = 100

// CaptureToken is a capture token as the API shows it: never the token, only its last 4 characters.
type CaptureToken struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is
	ID             uuid.UUID           `json:"id"`
	BusinessLineID uuid.UUID           `json:"businessLineId" doc:"The one business line its captures go to"`
	Name           string              `json:"name"`
	AllowDeals     bool                `json:"allowDeals" doc:"true: a capture with it may open a deal instead of a lead"`
	TokenHint      string              `json:"tokenHint" doc:"The token's last 4 characters, to recognise it"`
	CreatedAt      time.Time           `json:"createdAt"`
	CreatedBy      contact.Attribution `json:"createdBy"`
	ExpiresAt      *time.Time          `json:"expiresAt,omitempty" doc:"When it stops working; absent: it works until revoked"`
	RevokedAt      *time.Time          `json:"revokedAt,omitempty" doc:"When it was revoked; absent while it is in use"`
	LastUsedAt     *time.Time          `json:"lastUsedAt,omitempty" doc:"When it last authenticated a request, to within 5 minutes; absent if it never has"`
}

func tokenFrom(t *db.CaptureToken) CaptureToken {
	return CaptureToken{
		ID: t.ID, BusinessLineID: t.BusinessLineID, Name: t.Name, AllowDeals: t.AllowDeals, TokenHint: t.TokenHint,
		CreatedAt: t.CreatedAt, CreatedBy: contact.Attribution{Kind: command.ActorKind(t.CreatedByKind), ID: t.CreatedByID},
		ExpiresAt: t.ExpiresAt, RevokedAt: t.RevokedAt, LastUsedAt: t.LastUsedAt,
	}
}

func tokenRefs(t *db.CaptureToken) []command.EntityRef {
	return []command.EntityRef{command.InLine("capture_token", t.ID, t.BusinessLineID)}
}

func checkTokenName(name string) error {
	if err := command.CheckLine("the name", name, MaxTokenName); err != nil {
		return fmt.Errorf("check the name: %w", err)
	}
	return nil
}

// CreateCaptureTokenInput is the input of capture_token.create.
type CreateCaptureTokenInput struct {
	Name           string     `json:"name" minLength:"1" maxLength:"100" doc:"What the token is for, e.g. Website signup form; surrounding spaces are dropped"`
	BusinessLineID uuid.UUID  `json:"businessLineId" doc:"The business line (not archived) its captures go to"`
	AllowDeals     bool       `json:"allowDeals,omitempty" doc:"true: a capture with it may open a deal in a pipeline of the line instead of a lead"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty" doc:"When it stops working, in the future; absent: it works until revoked"`
}

// BusinessLines is the token's line.
func (in CreateCaptureTokenInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLineID} }

// VersionOf says creating a token checks no version.
func (CreateCaptureTokenInput) VersionOf() string { return command.NoVersion }

// Validate refuses a blank name, or one with control characters.
func (in CreateCaptureTokenInput) Validate() error { return checkTokenName(in.Name) }

// CreatedCaptureToken is the answer of capture_token.create: the token's record and, this once, the token.
type CreatedCaptureToken struct {
	CaptureToken
	Secret string `json:"token,omitempty" doc:"The token (crmc_ and 43 characters), shown only in this answer: store it in the calling app's backend now and send it as Authorization: Bearer <token>. A replay under the Idempotency-Key leaves it out."`
}

// EventResult keeps the record without the token in the event and the idempotency result.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o CreatedCaptureToken) EventResult() any {
	o.Secret = ""
	return o
}

// CreateToken creates a capture token (docs/SPEC.md R-3.9.1).
var CreateToken = command.Define(command.Info{
	Name: "capture_token.create", Permission: command.PermSettings,
	Summary: "Create a capture token",
	Description: "A token another app's backend runs capture.submit with, into one business line. The answer holds the token, shown only once; " +
		"the server keeps only its SHA-256 and its last 4 characters.",
}, createToken)

func createToken(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateCaptureTokenInput) (CreatedCaptureToken, []command.EntityRef, error) {
	if in.ExpiresAt != nil && !in.ExpiresAt.After(tx.Now()) {
		return CreatedCaptureToken{}, nil, command.Invalid(command.CodeInvalidInput, "expiresAt is not in the future")
	}
	if _, err := pipeline.LockLine(ctx, tx, actor, in.BusinessLineID); err != nil {
		return CreatedCaptureToken{}, nil, fmt.Errorf("business line %s: %w", in.BusinessLineID, err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return CreatedCaptureToken{}, nil, fmt.Errorf("capture token id: %w", err)
	}
	secret, hash, hint := NewToken()
	kind, by := contact.Creator(actor)
	t, err := tx.Q.CreateCaptureToken(ctx, db.CreateCaptureTokenParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: in.BusinessLineID, Name: strings.TrimSpace(in.Name),
		AllowDeals: in.AllowDeals, TokenHash: hash, TokenHint: hint, CreatedByKind: kind, CreatedByID: by, ExpiresAt: in.ExpiresAt,
	})
	if err != nil {
		return CreatedCaptureToken{}, nil, fmt.Errorf("create the capture token: %w", err)
	}
	return CreatedCaptureToken{CaptureToken: tokenFrom(&t), Secret: secret}, tokenRefs(&t), nil
}

// RevokeCaptureTokenInput names a capture token.
type RevokeCaptureTokenInput struct {
	TokenID uuid.UUID `json:"tokenId"`
}

// VersionOf says the token commands check no version.
func (RevokeCaptureTokenInput) VersionOf() string { return command.NoVersion }

// RevokeToken revokes a capture token for good (docs/SPEC.md R-3.9.1).
var RevokeToken = command.Define(command.Info{
	Name: "capture_token.revoke", Permission: command.PermSettings,
	Summary:     "Revoke a capture token",
	Description: "From now on, requests with the token are 401 unauthenticated. Revoking a revoked token changes nothing.",
}, revokeToken)

func revokeToken(ctx context.Context, tx command.Tx, actor *command.Actor, in RevokeCaptureTokenInput) (CaptureToken, []command.EntityRef, error) {
	locked, err := lockToken(ctx, tx, actor, in.TokenID)
	if err != nil {
		return CaptureToken{}, nil, err
	}
	t, err := tx.Q.RevokeCaptureToken(ctx, db.RevokeCaptureTokenParams{WorkspaceID: actor.Workspace, ID: locked.ID})
	if err != nil {
		return CaptureToken{}, nil, fmt.Errorf("revoke the capture token: %w", err)
	}
	return tokenFrom(&t), tokenRefs(&t), nil
}

// RenameCaptureTokenInput is the input of capture_token.rename.
type RenameCaptureTokenInput struct {
	TokenID uuid.UUID `json:"tokenId"`
	Name    string    `json:"name" minLength:"1" maxLength:"100" doc:"Surrounding spaces are dropped"`
}

// VersionOf says renaming a token checks no version.
func (RenameCaptureTokenInput) VersionOf() string { return command.NoVersion }

// Validate refuses a blank name, or one with control characters.
func (in RenameCaptureTokenInput) Validate() error { return checkTokenName(in.Name) }

// RenamedCaptureToken is the answer of capture_token.rename: the token and what changed.
type RenamedCaptureToken struct {
	CaptureToken
	Changes []command.Change `json:"changes" nullable:"false"`
}

// RenameToken renames a capture token, revoked or not (docs/SPEC.md R-3.9.1).
var RenameToken = command.Define(command.Info{
	Name: "capture_token.rename", Permission: command.PermSettings,
	Summary: "Rename a capture token",
}, renameToken)

func renameToken(ctx context.Context, tx command.Tx, actor *command.Actor, in RenameCaptureTokenInput) (RenamedCaptureToken, []command.EntityRef, error) {
	locked, err := lockToken(ctx, tx, actor, in.TokenID)
	if err != nil {
		return RenamedCaptureToken{}, nil, err
	}
	name := strings.TrimSpace(in.Name)
	changes := command.AddChange([]command.Change{}, "name", locked.Name, name)
	t := locked
	if len(changes) > 0 {
		if t, err = tx.Q.RenameCaptureToken(ctx, db.RenameCaptureTokenParams{WorkspaceID: actor.Workspace, ID: locked.ID, Name: name}); err != nil {
			return RenamedCaptureToken{}, nil, fmt.Errorf("rename the capture token: %w", err)
		}
	}
	return RenamedCaptureToken{CaptureToken: tokenFrom(&t), Changes: changes}, tokenRefs(&t), nil
}

// lockToken locks a token of a line the actor may see (another's is not found, R-2.6).
func lockToken(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.CaptureToken, error) {
	t, err := tx.Q.LockCaptureToken(ctx, db.LockCaptureTokenParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(t.BusinessLineID)):
		return db.CaptureToken{}, ErrTokenNotFound
	case err != nil:
		return db.CaptureToken{}, fmt.Errorf("read the capture token: %w", err)
	}
	return t, nil
}

// Reader runs the capture tokens' query.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Tokens lists the workspace's capture tokens (of the line, when one is given), revoked and expired ones
// too, newest first. Only owners and admins may (permission settings, else command.ErrForbidden).
func (r *Reader) Tokens(ctx context.Context, actor *command.Actor, line uuid.UUID) ([]CaptureToken, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return nil, errors.New("capture: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermSettings) {
		return nil, command.ErrForbidden
	}
	var filter *uuid.UUID
	if line != uuid.Nil {
		filter = &line
	}
	out := []CaptureToken{}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		rows, err := q.ListCaptureTokens(ctx, db.ListCaptureTokensParams{WorkspaceID: actor.Workspace, BusinessLineID: filter})
		if err != nil {
			return fmt.Errorf("list the capture tokens: %w", err)
		}
		for i := range rows {
			if actor.CanAccessLine(rows[i].BusinessLineID) {
				out = append(out, tokenFrom(&rows[i]))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("capture: read: %w", err)
	}
	return out, nil
}
