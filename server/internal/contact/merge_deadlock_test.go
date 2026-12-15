package contact_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// An update of a person that re-sends a person_ref naming M holds that person and share-locks M,
// while a merge of M holds M and rewrites the references to it, that person's among them: the two
// wait on each other and Postgres aborts one with 40P01. The command layer runs the aborted one again,
// so neither is a server error: both succeed, or the update is refused because M is merged by then.
// Either way the reference names the survivor afterwards (R-3.3.8).
func TestUpdateReferringToAMergedPersonDoesNotFailTheServer(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	ctx := context.Background()
	e.refField(t, c.owner, customfield.EntityPerson, nil, "referrer", customfield.TypePersonRef)
	s := e.newPerson(t, c.owner, "Survivor")
	m := e.newPerson(t, c.owner, "Merged")
	h := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{
		Name: "Holder", Custom: contact.Custom{"referrer": refValue(m.ID)},
	}).Person

	merged, updated := make(chan error, 1), make(chan error, 1)
	err := e.store.WithTenant(ctx, c.ws, func(q *db.Queries, _ pgx.Tx) error {
		// M is held, so the merge waits for it first and gets it first, and the update takes the
		// holder and then waits for M behind the merge.
		if _, err := q.LockPerson(ctx, db.LockPersonParams{WorkspaceID: c.ws, ID: m.ID}); err != nil {
			return err
		}
		go func() {
			_, err := e.layer.Run(ctx, c.member, "person.merge", contact.MergePeopleInput{SurvivorID: s.ID, MergedID: m.ID}, command.Options{})
			merged <- err
		}()
		e.waitForLockWaits(ctx, t, c.ws, 1, merged)
		go func() {
			_, err := e.layer.Run(ctx, c.member, "person.update",
				contact.UpdatePersonInput{PersonID: h.ID, Custom: contact.Custom{"referrer": refValue(m.ID)}}, command.Options{})
			updated <- err
		}()
		e.waitForLockWaits(ctx, t, c.ws, 2, updated)
		return nil
	})
	if err != nil {
		t.Fatalf("hold the merged person: %v", err)
	}
	if err := <-merged; err != nil {
		t.Fatalf("person.merge: %v", err)
	}
	if err := <-updated; err != nil {
		if _, expected := errors.AsType[*command.Error](err); !expected {
			t.Fatalf("person.update: %v, want success or an expected refusal", err)
		}
	}
	if got := e.person(t, c.owner, h.ID).Custom["referrer"]; string(got) != string(refValue(s.ID)) {
		t.Errorf("the holder's referrer is %s, want the survivor %s", got, s.ID)
	}
}

// waitForLockWaits returns once n sessions of the test's database wait for a lock, or fails the test
// when the command running in the background ends (or 10 seconds pass) first.
func (e env) waitForLockWaits(ctx context.Context, t *testing.T, ws uuid.UUID, n int, done chan error) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("the command ended before it waited for a lock: %v", err)
		default:
		}
		var waiting int
		err := e.store.WithTenant(ctx, ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		})
		if err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
	}
	t.Fatalf("%d sessions never waited for a lock", n)
}
