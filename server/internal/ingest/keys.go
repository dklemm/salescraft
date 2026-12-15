package ingest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxLiveKeys is the most ingest keys in use (not revoked) a product may have: two, so a key is
// rotated without a gap: create the new one, deploy it, revoke the old one.
const MaxLiveKeys = 2

// MaxKeyName is the longest name of an ingest key, in characters.
const MaxKeyName = 100

// SigningKey is an ingest key as the API shows it: never its secret, only the secret's last 4 characters.
type SigningKey struct {
	ID         uuid.UUID  `json:"id" doc:"The key's id: the X-CRM-Key-Id header of the requests it signs"`
	ProductID  uuid.UUID  `json:"productId"`
	Name       string     `json:"name"`
	SecretHint string     `json:"secretHint" doc:"The last 4 characters of the key's secret, to recognise it"`
	CreatedAt  time.Time  `json:"createdAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty" doc:"When the key was revoked; absent while it is in use"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" doc:"When the key last signed a request, to within 5 minutes; absent if it never has"`
}

func keyFrom(k *db.IngestKey) SigningKey {
	return SigningKey{
		ID: k.ID, ProductID: k.ProductID, Name: k.Name, SecretHint: k.SecretHint, CreatedAt: k.CreatedAt,
		RevokedAt: k.RevokedAt, LastUsedAt: k.LastUsedAt,
	}
}

// CreateKeyInput is the input of ingest_key.create.
type CreateKeyInput struct {
	ProductID uuid.UUID `json:"productId"`
	Name      string    `json:"name" minLength:"1" maxLength:"100" doc:"What the key is for, e.g. Production; surrounding spaces are dropped."`
}

// VersionOf says creating a key checks no version.
func (CreateKeyInput) VersionOf() string { return command.NoVersion }

// Validate refuses a blank name, or one with control characters.
func (in CreateKeyInput) Validate() error { return checkKeyName(in.Name) }

func checkKeyName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" || len([]rune(n)) > MaxKeyName || strings.ContainsFunc(n, unicode.IsControl) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("the name: 1 to %d characters, not blank, no control characters", MaxKeyName))
	}
	return nil
}

// CreatedSigningKey is the answer of ingest_key.create: the key and, this once, its secret.
type CreatedSigningKey struct {
	SigningKey
	Secret string `json:"secret,omitempty" doc:"The key's signing secret (crmi_ and 43 characters), shown only in this answer: store it in the product's backend now. A replay under the Idempotency-Key leaves it out."`
}

// EventResult keeps the key without its secret in the event and the idempotency result.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o CreatedSigningKey) EventResult() any {
	o.Secret = ""
	return o
}

// RevokeKeyInput is the input of ingest_key.revoke.
type RevokeKeyInput struct {
	KeyID uuid.UUID `json:"keyId"`
}

// VersionOf says revoking a key checks no version.
func (RevokeKeyInput) VersionOf() string { return command.NoVersion }

// Commands are the ingest keys' commands (permission settings: owners and admins). secrets derives the
// new keys' secrets; nil (no CRM_INGEST_KEY) makes ingest_key.create answer ErrNotConfigured.
func Commands(secrets *Secrets) []command.Command {
	return []command.Command{
		command.Define(command.Info{
			Name: "ingest_key.create", Permission: command.PermSettings,
			Summary: "Create an ingest key for a product",
			Description: "A key the product's backend signs its events with (POST /ingest/v1/events). The answer holds the key's secret, " +
				"shown only once. A product has at most two keys in use, so one is rotated without a gap.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateKeyInput) (CreatedSigningKey, []command.EntityRef, error) {
			return createKey(ctx, tx, actor, secrets, in)
		}),
		command.Define(command.Info{
			Name: "ingest_key.revoke", Permission: command.PermSettings,
			Summary:     "Revoke an ingest key",
			Description: "From now on, requests signed with the key are refused. Revoking a revoked key changes nothing.",
		}, revokeKey),
	}
}

func createKey(ctx context.Context, tx command.Tx, actor *command.Actor, secrets *Secrets, in CreateKeyInput) (CreatedSigningKey, []command.EntityRef, error) {
	if secrets == nil {
		return CreatedSigningKey{}, nil, ErrNotConfigured
	}
	p, err := tx.Q.LockProduct(ctx, db.LockProductParams{WorkspaceID: actor.Workspace, ID: in.ProductID})
	if errors.Is(err, pgx.ErrNoRows) {
		return CreatedSigningKey{}, nil, pipeline.ErrProductNotFound
	}
	if err != nil {
		return CreatedSigningKey{}, nil, fmt.Errorf("read the product: %w", err)
	}
	if !actor.CanAccessLine(p.BusinessLineID) {
		return CreatedSigningKey{}, nil, pipeline.ErrProductNotFound
	}
	if p.ArchivedAt != nil {
		return CreatedSigningKey{}, nil, pipeline.ErrProductArchived
	}
	// The product first, then its line, as the catalogue's commands lock them.
	if _, err = pipeline.LockLine(ctx, tx, actor, p.BusinessLineID); err != nil {
		return CreatedSigningKey{}, nil, fmt.Errorf("business line %s: %w", p.BusinessLineID, err)
	}
	live, err := tx.Q.CountLiveIngestKeys(ctx, db.CountLiveIngestKeysParams{WorkspaceID: actor.Workspace, ProductID: p.ID})
	if err != nil {
		return CreatedSigningKey{}, nil, fmt.Errorf("count the product's keys: %w", err)
	}
	if live >= MaxLiveKeys {
		return CreatedSigningKey{}, nil, ErrKeyLimit
	}
	id, err := uuid.NewV7()
	if err != nil {
		return CreatedSigningKey{}, nil, fmt.Errorf("ingest key id: %w", err)
	}
	salt := make([]byte, SaltBytes)
	_, _ = rand.Read(salt) // crypto/rand.Read never fails
	secret, err := secrets.Secret(actor.Workspace, id, salt)
	if err != nil {
		return CreatedSigningKey{}, nil, err
	}
	byKind, byID := contact.Creator(actor)
	k, err := tx.Q.CreateIngestKey(ctx, db.CreateIngestKeyParams{
		WorkspaceID: actor.Workspace, ID: id, ProductID: p.ID, Name: strings.TrimSpace(in.Name), Salt: salt,
		SecretHint: hint(secret), CreatedByKind: byKind, CreatedByID: byID,
	})
	if err != nil {
		return CreatedSigningKey{}, nil, fmt.Errorf("create the ingest key: %w", err)
	}
	return CreatedSigningKey{SigningKey: keyFrom(&k), Secret: secret}, refs(k.ID, p.ID, p.BusinessLineID), nil
}

func refs(key, product, line uuid.UUID) []command.EntityRef {
	return []command.EntityRef{command.InLine("ingest_key", key, line), command.InLine("product", product, line)}
}

func revokeKey(ctx context.Context, tx command.Tx, actor *command.Actor, in RevokeKeyInput) (SigningKey, []command.EntityRef, error) {
	locked, err := tx.Q.LockIngestKey(ctx, db.LockIngestKeyParams{WorkspaceID: actor.Workspace, ID: in.KeyID})
	if errors.Is(err, pgx.ErrNoRows) {
		return SigningKey{}, nil, ErrKeyNotFound
	}
	if err != nil {
		return SigningKey{}, nil, fmt.Errorf("read the ingest key: %w", err)
	}
	if !actor.CanAccessLine(locked.BusinessLineID) {
		return SigningKey{}, nil, ErrKeyNotFound
	}
	k, err := tx.Q.RevokeIngestKey(ctx, db.RevokeIngestKeyParams{WorkspaceID: actor.Workspace, ID: locked.ID})
	if err != nil {
		return SigningKey{}, nil, fmt.Errorf("revoke the ingest key: %w", err)
	}
	return keyFrom(&k), refs(k.ID, k.ProductID, locked.BusinessLineID), nil
}

// Reader runs the ingest keys' query.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Keys lists a product's ingest keys, revoked ones too, newest first. Only owners and admins may
// (permission settings, else command.ErrForbidden); a product that does not exist or is of a line
// hidden from the reader is pipeline.ErrProductNotFound.
func (r *Reader) Keys(ctx context.Context, actor *command.Actor, product uuid.UUID) ([]SigningKey, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return nil, errors.New("ingest: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermSettings) {
		return nil, command.ErrForbidden
	}
	var out []SigningKey
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		p, err := q.GetIngestProduct(ctx, db.GetIngestProductParams{WorkspaceID: actor.Workspace, ID: product})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)) {
			return pipeline.ErrProductNotFound
		}
		if err != nil {
			return fmt.Errorf("read the product: %w", err)
		}
		rows, err := q.ListIngestKeys(ctx, db.ListIngestKeysParams{WorkspaceID: actor.Workspace, ProductID: product})
		if err != nil {
			return fmt.Errorf("list the ingest keys: %w", err)
		}
		out = make([]SigningKey, len(rows))
		for i := range rows {
			out[i] = keyFrom(&rows[i])
		}
		return nil
	})
	if err != nil {
		if expected, ok := errors.AsType[*command.Error](err); ok {
			return nil, expected
		}
		return nil, fmt.Errorf("ingest: read: %w", err)
	}
	return out, nil
}
