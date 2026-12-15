package ingest_test

import (
	"errors"
	"net/http"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// docs/SPEC.md R-3.10.4, R-3.10.6: an event id the product sent before is a duplicate and changes
// nothing: within one batch, in a later request (beyond the idempotency keys' 24 hours: the id is kept
// with the signal), and for another user of the same product. Another product's events have ids of
// their own.
func TestDuplicateEvents(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)

	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("evt_1", "evt_1")))
	results := resultsOf(t, resp)
	if resp.status != http.StatusOK || len(results) != 2 || results[0]["status"] != ingest.StatusCreated || results[1]["status"] != ingest.StatusDuplicate {
		t.Fatalf("status %d: %s", resp.status, resp.raw)
	}
	if results[1]["leadId"] != nil || results[1]["personId"] != nil || results[1]["problem"] != nil {
		t.Errorf("a duplicate's result %v", results[1])
	}
	counts := func() [4]int {
		return [4]int{
			e.count(t, tn.ws, "SELECT count(*) FROM signals"),
			e.count(t, tn.ws, "SELECT count(*) FROM leads"),
			e.count(t, tn.ws, "SELECT count(*) FROM people"),
			e.count(t, tn.ws, "SELECT count(*) FROM events WHERE command = 'ingest.record'"),
		}
	}
	want := [4]int{1, 1, 1, 1}
	if got := counts(); got != want {
		t.Fatalf("signals, leads, people, events %v, want %v", got, want)
	}

	// Later, in another request: still a duplicate.
	resp = e.send(t, e.signed(tn, k.ID, k.Secret, batch("evt_1")))
	if r := resultsOf(t, resp); len(r) != 1 || r[0]["status"] != ingest.StatusDuplicate {
		t.Fatalf("a later request: %s", resp.raw)
	}
	// The same id for another user of the product: a duplicate too, and no one is created for them.
	ev := productEvent("evt_1", "signup", "u_other", "other@example.com")
	_, err := e.recordEvent(tn, k.ID, &ev)
	wantCode(t, err, "ingest_event_duplicate")
	if got := counts(); got != want {
		t.Errorf("after duplicates: signals, leads, people, events %v, want %v", got, want)
	}

	// Another product of the workspace: the same id is a new event.
	other := mustRun[pipeline.Product](t, e, tn.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: tn.line, Name: "Other"}).ID
	otherKey := mustRun[ingest.CreatedSigningKey](t, e, tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: other, Name: "K"})
	tn2 := tn
	tn2.product = other
	ev = productEvent("evt_1", "signup", "u_1", "ada@example.com")
	e.mustRecord(t, tn2, otherKey.ID, &ev)
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals WHERE external_event_id = 'evt_1'"); n != 2 {
		t.Errorf("%d signals with the id across two products, want 2", n)
	}
}

// Requests sending the same event at the same moment record it once: the others are duplicates, for
// the same user (the product user's lock) and for different users (the signals' unique id).
func TestConcurrentDuplicates(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	const n = 8
	for _, sameUser := range []bool{true, false} {
		id := "evt_same_" + strconv.FormatBool(sameUser)
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			created int
			leads   = map[uuid.UUID]bool{}
		)
		for i := range n {
			wg.Go(func() {
				user := "u_1"
				if !sameUser {
					user = "u_" + strconv.Itoa(i)
				}
				ev := productEvent(id, "usage", user, user+"@example.com")
				out, err := e.recordEvent(tn, k.ID, &ev)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					created++
					leads[out.LeadID] = true
					return
				}
				if ce, ok := asCommandError(err); !ok || ce.Code != "ingest_event_duplicate" {
					t.Errorf("event %s: %v", id, err)
				}
			})
		}
		wg.Wait()
		if created != 1 || len(leads) != 1 {
			t.Errorf("same user %v: %d recorded, %d leads; want 1 each", sameUser, created, len(leads))
		}
		if got := e.count(t, tn.ws, "SELECT count(*) FROM signals WHERE external_event_id = $1", id); got != 1 {
			t.Errorf("same user %v: %d signals", sameUser, got)
		}
	}
}

func asCommandError(err error) (*command.Error, bool) {
	return errors.AsType[*command.Error](err)
}
