package ingest_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// ingest_key.create answers the key's secret once: derived from the server key and the stored salt,
// never stored, and kept neither in the event nor in the idempotency result, so a replay leaves it out
// (docs/SPEC.md R-3.10.1, R-3.10.2; docs/assumptions/inbound.md#a6).
func TestCreateKeyShowsTheSecretOnce(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	opts := command.Options{IdempotencyKey: "create-key-1"}
	res, err := e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "  Production "}, opts)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := res.Output.(ingest.CreatedSigningKey)
	if !strings.HasPrefix(k.Secret, ingest.SecretPrefix) || len(k.Secret) != 48 {
		t.Fatalf("secret %q is not crmi_ and 43 characters", k.Secret)
	}
	if k.Name != "Production" || k.ProductID != tn.product || k.SecretHint != k.Secret[len(k.Secret)-4:] || k.RevokedAt != nil || k.LastUsedAt != nil {
		t.Errorf("key %+v", k.SigningKey)
	}

	row := e.keyRow(t, tn.ws, k.ID)
	derived, err := e.secrets.Secret(tn.ws, k.ID, row.Salt)
	if err != nil || derived != k.Secret {
		t.Errorf("the secret is not the one derived from the stored salt: %v", err)
	}
	if row.CreatedByKind != "user" || row.CreatedByID == nil || *row.CreatedByID != tn.owner.ID {
		t.Errorf("created by %s %v", row.CreatedByKind, row.CreatedByID)
	}
	// Another server key derives another secret from the same row: the database alone signs nothing.
	if other, _ := ingest.NewSecrets([]byte("another server key of 32 bytes!!")).Secret(tn.ws, k.ID, row.Salt); other == k.Secret {
		t.Error("another server key derived the same secret")
	}

	replay, err := e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "  Production "}, opts)
	if err != nil || !replay.Replayed {
		t.Fatalf("replay: %v (replayed %v)", err, replay.Replayed)
	}
	if out, err := json.Marshal(replay.Output); err != nil || strings.Contains(string(out), k.Secret) || strings.Contains(string(out), `"secret"`) {
		t.Errorf("the replay holds the secret: %s (%v)", out, err)
	}
	for table, dump := range e.dump(t, tn.ws) {
		if strings.Contains(dump, k.Secret) || strings.Contains(dump, k.Secret[len(ingest.SecretPrefix):]) {
			t.Errorf("table %s holds the secret", table)
		}
	}
}

// dump is every row of the tables a key's creation writes, as text.
func (e *env) dump(t *testing.T, ws uuid.UUID) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		for _, table := range []string{"events", "idempotency_keys", "ingest_keys"} {
			var s string
			if err := tx.QueryRow(t.Context(), "SELECT coalesce(string_agg(t::text, E'\\n'), '') FROM "+table+" t").Scan(&s); err != nil {
				return err
			}
			out[table] = s
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A product has at most two keys in use, so one is rotated without a gap; revoking one makes room. A
// revoked key stays listed; revoking it again changes nothing (R-3.10.1).
func TestKeyLimitAndRevoke(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	first, second := e.newKey(t, tn), e.newKey(t, tn)
	_, err := e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "Third"})
	wantCode(t, err, "ingest_key_limit")

	revoked := mustRun[ingest.SigningKey](t, e, tn.owner, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: first.ID})
	if revoked.RevokedAt == nil {
		t.Fatal("the key is not revoked")
	}
	again := mustRun[ingest.SigningKey](t, e, tn.owner, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: first.ID})
	if again.RevokedAt == nil || !again.RevokedAt.Equal(*revoked.RevokedAt) {
		t.Errorf("revoking again moved revokedAt: %v -> %v", revoked.RevokedAt, again.RevokedAt)
	}
	third := e.newKey(t, tn)

	keys, err := ingest.NewReader(e.store).Keys(t.Context(), tn.owner, tn.product)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 || keys[0].ID != third.ID || keys[1].ID != second.ID || keys[2].ID != first.ID || keys[2].RevokedAt == nil {
		t.Errorf("keys %+v, want the three newest first, the first revoked", keys)
	}
	for _, k := range keys {
		if out, mErr := json.Marshal(k); mErr != nil || strings.Contains(string(out), "secret\"") {
			t.Errorf("the list shows a secret: %s (%v)", out, mErr)
		}
	}
	_, err = e.run(tn.owner, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: uuid.Must(uuid.NewV7())})
	wantCode(t, err, "ingest_key_not_found")
}

// Ingest keys are settings: owners and admins only (docs/SPEC.md §2); a product that is not there,
// archived or of a line hidden from the actor is refused; without CRM_INGEST_KEY no key can be made.
func TestKeyRefusals(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	admin := person(tn.ws, command.RoleAdmin)
	e.newKey(t, tenant{ws: tn.ws, owner: admin, line: tn.line, product: tn.product})

	member := person(tn.ws, command.RoleMember)
	_, err := e.run(member, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "Mine"})
	wantCode(t, err, "forbidden")
	_, err = ingest.NewReader(e.store).Keys(t.Context(), member, tn.product)
	wantCode(t, err, "forbidden")

	_, err = e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: uuid.Must(uuid.NewV7()), Name: "X"})
	wantCode(t, err, "product_not_found")
	_, err = ingest.NewReader(e.store).Keys(t.Context(), tn.owner, uuid.Must(uuid.NewV7()))
	wantCode(t, err, "product_not_found")
	_, err = e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "   "})
	wantCode(t, err, command.CodeInvalidInput)
	_, err = e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "a\tb"})
	wantCode(t, err, command.CodeInvalidInput)

	// Another tenant's product is not found from here.
	other := e.newTenant(t)
	_, err = e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: other.product, Name: "X"})
	wantCode(t, err, "product_not_found")
	otherKey := e.newKey(t, other)
	_, err = e.run(tn.owner, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: otherKey.ID})
	wantCode(t, err, "ingest_key_not_found")

	// crmd itself may make one (created by no one).
	system := &command.Actor{Kind: command.ActorSystem, Workspace: tn.ws}
	sys := mustRun[ingest.CreatedSigningKey](t, e, system, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "System"})
	if row := e.keyRow(t, tn.ws, sys.ID); row.CreatedByKind != "system" || row.CreatedByID != nil {
		t.Errorf("created by %s %v", row.CreatedByKind, row.CreatedByID)
	}

	mustRun[pipeline.UpdatedProduct](t, e, tn.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: tn.product})
	_, err = e.run(tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: tn.product, Name: "Late"})
	wantCode(t, err, "product_archived")

	off := command.NewLayer(e.store, command.MustRegistry(ingest.Commands(nil)...))
	_, err = off.Run(t.Context(), other.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: other.product, Name: "Off"}, command.Options{})
	wantCode(t, err, "ingest_not_configured")
}

// Line access never hides a key from those who manage them: owners and admins have every line,
// whatever list a membership once held. An integration (a key itself) holds no settings permission.
func TestKeysAreForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	restricted := person(tn.ws, command.RoleAdmin)
	restricted.Lines = command.OnlyLines(uuid.Must(uuid.NewV7()))
	// An admin has every line whatever their list says.
	if _, err := ingest.NewReader(e.store).Keys(t.Context(), restricted, tn.product); err != nil {
		t.Errorf("admin: %v", err)
	}
	// An integration of another line holds no settings permission at all.
	integration := &command.Actor{Kind: command.ActorIntegration, ID: k.ID, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{"ingest_key.revoke"}}
	_, err := e.run(integration, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: k.ID})
	wantCode(t, err, "forbidden")
	if _, err := ingest.NewReader(e.store).Keys(t.Context(), integration, tn.product); err == nil {
		t.Error("an integration listed the keys")
	}
}
