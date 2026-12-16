package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

const insertDraft = `INSERT INTO outreach_drafts (workspace_id, id, business_line_id, person_id, organisation_id, list_id,
	channel, subject, body, status, created_by_kind, decided_by_kind, decided_at, activity_id)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'user', $11, $12, $13)`

// draftRow is a row of outreach_drafts: a valid open email draft for a person unless a test changes it.
type draftRow struct {
	id, line               uuid.UUID
	person, org, list      *uuid.UUID
	channel, subject, body string
	status                 string
	decidedKind            *string
	decidedAt              *time.Time
	activity               *uuid.UUID
}

func (r *draftRow) args(ws uuid.UUID) []any {
	return []any{
		ws, r.id, r.line, r.person, r.org, r.list, r.channel, r.subject, r.body, r.status, r.decidedKind, r.decidedAt, r.activity,
	}
}

// The constraints of migration 27 that only the database enforces (docs/SPEC.md R-3.11.6): a uuidv7
// id, a known channel and status, a trimmed subject of at most 200 characters, a body that is not blank
// and at most 10,000, exactly one of a person and an organisation, decided exactly when not a draft
// (with who and when together), the touch's activity exactly when sent; and an app role that may set
// only the decision columns and re-point a draft at a merge's survivor, so the message a person
// reviewed is the one marked sent, and deletes no draft.
func TestOutreachDraftConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	must := func(sql string, args ...any) {
		t.Helper()
		if err := in(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var line, person, org, list, activity uuid.UUID
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		ctx := context.Background()
		var err error
		if line, err = insertBusinessLine(ctx, q, ws); err != nil {
			return err
		}
		if person, err = insertPerson(ctx, q, ws); err != nil {
			return err
		}
		if org, err = insertOrganisation(ctx, q, ws); err != nil {
			return err
		}
		if list, err = insertProspectList(ctx, q, ws, line); err != nil {
			return err
		}
		activity = newID(t)
		_, err = q.CreateTouchActivity(ctx, db.CreateTouchActivityParams{
			WorkspaceID: ws, ID: activity, Type: "email", Subject: "Hello", OccurredAt: time.Now(), CreatedByKind: "system", PersonID: &person, Body: "Hello",
		})
		return err
	})
	if err != nil {
		t.Fatalf("the draft's parents: %v", err)
	}
	user, now := "user", time.Now()
	valid := func() draftRow {
		return draftRow{id: newID(t), line: line, person: &person, list: &list, channel: "email", subject: "Your pilot", body: "Hello", status: "draft"}
	}
	for what, c := range map[string]struct {
		change     func(*draftRow)
		constraint string
	}{
		"a version 4 id":               {func(r *draftRow) { r.id = uuid.New() }, "outreach_drafts_id_check"},
		"an unknown channel":           {func(r *draftRow) { r.channel = "fax" }, "outreach_drafts_channel_check"},
		"an unknown status":            {func(r *draftRow) { r.status, r.decidedKind, r.decidedAt = "queued", &user, &now }, "outreach_drafts_status_check"},
		"a subject with spaces around": {func(r *draftRow) { r.subject = " Your pilot " }, "outreach_drafts_subject_check"},
		"a subject of 201 characters":  {func(r *draftRow) { r.subject = strings.Repeat("s", 201) }, "outreach_drafts_subject_check"},
		"a blank body":                 {func(r *draftRow) { r.body = "   " }, "outreach_drafts_body_check"},
		"a body of 10,001 characters":  {func(r *draftRow) { r.body = strings.Repeat("b", 10001) }, "outreach_drafts_body_check"},
		"both a person and an org":     {func(r *draftRow) { r.org = &org }, "outreach_drafts_one"},
		"neither a person nor an org":  {func(r *draftRow) { r.person = nil }, "outreach_drafts_one"},
		"a draft with a decider":       {func(r *draftRow) { r.decidedKind, r.decidedAt = &user, &now }, "outreach_drafts_decided"},
		"discarded without a decider":  {func(r *draftRow) { r.status = "discarded" }, "outreach_drafts_decided"},
		"discarded without its time":   {func(r *draftRow) { r.status, r.decidedKind = "discarded", &user }, "outreach_drafts_decided"},
		"sent without an activity":     {func(r *draftRow) { r.status, r.decidedKind, r.decidedAt = "sent", &user, &now }, "outreach_drafts_sent"},
		"discarded with an activity": {func(r *draftRow) {
			r.status, r.decidedKind, r.decidedAt, r.activity = "discarded", &user, &now, &activity
		}, "outreach_drafts_sent"},
		"a draft with an activity": {func(r *draftRow) { r.activity = &activity }, "outreach_drafts_sent"},
	} {
		r := valid()
		c.change(&r)
		wantCheck(t, in(insertDraft, r.args(ws)...), c.constraint, what)
	}

	// What the constraints let through: an open draft for a person, one for an organisation with the
	// longest subject and body, a sent one with its touch, a discarded one.
	open := valid()
	must(insertDraft, open.args(ws)...)
	toOrg := valid()
	toOrg.person, toOrg.org, toOrg.list, toOrg.subject, toOrg.body = nil, &org, nil, strings.Repeat("s", 200), strings.Repeat("b", 10000)
	must(insertDraft, toOrg.args(ws)...)
	sent := valid()
	sent.status, sent.decidedKind, sent.decidedAt, sent.activity = "sent", &user, &now, &activity
	must(insertDraft, sent.args(ws)...)
	discarded := valid()
	discarded.status, discarded.decidedKind, discarded.decidedAt = "discarded", &user, &now
	must(insertDraft, discarded.args(ws)...)

	// The app role decides a draft (the decision columns and version) and moves it to a merge's
	// survivor (person_id, organisation_id); it rewrites nothing a person reviewed and deletes none.
	must("UPDATE outreach_drafts SET status = 'discarded', decided_by_kind = 'user', decided_at = now(), version = version + 1 WHERE id = $1", open.id)
	must("UPDATE outreach_drafts SET person_id = $2, version = version + 1 WHERE id = $1", open.id, person)
	must("UPDATE outreach_drafts SET organisation_id = $2, version = version + 1 WHERE id = $1", toOrg.id, org)
	for _, sql := range []string{
		"UPDATE outreach_drafts SET body = 'Other' WHERE id = $1",
		"UPDATE outreach_drafts SET subject = 'Other' WHERE id = $1",
		"UPDATE outreach_drafts SET channel = 'phone' WHERE id = $1",
		"UPDATE outreach_drafts SET business_line_id = business_line_id WHERE id = $1",
		"UPDATE outreach_drafts SET list_id = NULL WHERE id = $1",
		"UPDATE outreach_drafts SET created_by_kind = 'agent' WHERE id = $1",
		"UPDATE outreach_drafts SET created_at = now() WHERE id = $1",
		"DELETE FROM outreach_drafts WHERE id = $1",
	} {
		wantCode(t, in(sql, sent.id), insufficientPrivilege, sql)
	}
}
