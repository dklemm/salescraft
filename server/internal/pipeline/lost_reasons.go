package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreateLostReasonInput is the input of lost_reason.create.
type CreateLostReasonInput struct {
	Label string `json:"label" minLength:"1" maxLength:"100" doc:"Unique among the reasons in use, whatever its case; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong label.
func (in CreateLostReasonInput) Validate() error { return checkName("the label", in.Label) }

// CreateLostReason adds a reason at the end of the workspace's lost reasons.
var CreateLostReason = command.Define(command.Info{
	Name: "lost_reason.create", Permission: command.PermSettings,
	Summary: "Add a lost reason",
}, createLostReason)

func createLostReason(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateLostReasonInput) (LostReason, []command.EntityRef, error) {
	if err := tx.Q.LockLostReasons(ctx, actor.Workspace); err != nil {
		return LostReason{}, nil, fmt.Errorf("lock the lost reasons: %w", err)
	}
	r, err := insertLostReason(ctx, tx, actor, in.Label)
	if err != nil {
		return LostReason{}, nil, err
	}
	return lostReasonFrom(&r), []command.EntityRef{{Type: "lost_reason", ID: r.ID}}, nil
}

// insertLostReason adds a reason at the end of the list; the caller holds LockLostReasons.
func insertLostReason(ctx context.Context, tx command.Tx, actor *command.Actor, label string) (db.LostReason, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return db.LostReason{}, fmt.Errorf("lost reason id: %w", err)
	}
	r, err := tx.Q.CreateLostReason(ctx, db.CreateLostReasonParams{WorkspaceID: actor.Workspace, ID: id, Label: strings.TrimSpace(label)})
	if store.UniqueViolation(err, "lost_reasons_label") {
		return db.LostReason{}, ErrLostReasonLabelTaken
	}
	if err != nil {
		return db.LostReason{}, fmt.Errorf("create the lost reason: %w", err)
	}
	return r, nil
}

// UpdateLostReasonInput is the input of lost_reason.update.
type UpdateLostReasonInput struct {
	LostReasonID uuid.UUID `json:"lostReasonId"`
	Label        string    `json:"label" minLength:"1" maxLength:"100" doc:"Unique among the reasons in use, whatever its case; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong label.
func (in UpdateLostReasonInput) Validate() error { return checkName("the label", in.Label) }

// UpdatedLostReason is the answer of lost_reason.update and lost_reason.archive: the reason and what changed.
type UpdatedLostReason struct {
	LostReason
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateLostReason relabels a lost reason (If-Match: the reason's version); deals lost for it show the
// new label.
var UpdateLostReason = command.Define(command.Info{
	Name: "lost_reason.update", Permission: command.PermSettings,
	Summary: "Relabel a lost reason",
}, updateLostReason)

func updateLostReason(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateLostReasonInput) (UpdatedLostReason, []command.EntityRef, error) {
	r, err := lockLostReason(ctx, tx, actor, in.LostReasonID)
	if err != nil {
		return UpdatedLostReason{}, nil, err
	}
	if r.ArchivedAt != nil {
		return UpdatedLostReason{}, nil, ErrLostReasonArchived
	}
	label := strings.TrimSpace(in.Label)
	changes := command.AddChange([]command.Change{}, "label", r.Label, label)
	if len(changes) > 0 {
		r, err = tx.Q.RelabelLostReason(ctx, db.RelabelLostReasonParams{WorkspaceID: actor.Workspace, ID: r.ID, Label: label})
		if store.UniqueViolation(err, "lost_reasons_label") {
			return UpdatedLostReason{}, nil, ErrLostReasonLabelTaken
		}
		if err != nil {
			return UpdatedLostReason{}, nil, fmt.Errorf("relabel the lost reason: %w", err)
		}
	}
	return UpdatedLostReason{LostReason: lostReasonFrom(&r), Changes: changes}, []command.EntityRef{{Type: "lost_reason", ID: r.ID}}, nil
}

// ArchiveLostReasonInput is the input of lost_reason.archive.
type ArchiveLostReasonInput struct {
	LostReasonID uuid.UUID `json:"lostReasonId"`
}

// ArchiveLostReason stops offering a lost reason; deals lost for it keep it. Archiving an archived
// reason changes nothing.
var ArchiveLostReason = command.Define(command.Info{
	Name: "lost_reason.archive", Permission: command.PermSettings,
	Summary: "Archive a lost reason",
}, archiveLostReason)

func archiveLostReason(ctx context.Context, tx command.Tx, actor *command.Actor, in ArchiveLostReasonInput) (UpdatedLostReason, []command.EntityRef, error) {
	// A reorder lists the reasons in use under this lock; archiving under it too keeps a reason from
	// leaving that list between the reorder's check and its update.
	if err := tx.Q.LockLostReasons(ctx, actor.Workspace); err != nil {
		return UpdatedLostReason{}, nil, fmt.Errorf("lock the lost reasons: %w", err)
	}
	r, err := lockLostReason(ctx, tx, actor, in.LostReasonID)
	if err != nil {
		return UpdatedLostReason{}, nil, err
	}
	changes := []command.Change{}
	if r.ArchivedAt == nil {
		if r, err = tx.Q.ArchiveLostReason(ctx, db.ArchiveLostReasonParams{WorkspaceID: actor.Workspace, ID: r.ID}); err != nil {
			return UpdatedLostReason{}, nil, fmt.Errorf("archive the lost reason: %w", err)
		}
		changes = append(changes, command.Change{Field: "archivedAt", From: nil, To: r.ArchivedAt})
	}
	return UpdatedLostReason{LostReason: lostReasonFrom(&r), Changes: changes}, []command.EntityRef{{Type: "lost_reason", ID: r.ID}}, nil
}

// lockLostReason locks a lost reason of the workspace, at the version the caller read.
func lockLostReason(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.LostReason, error) {
	r, err := tx.Q.LockLostReason(ctx, db.LockLostReasonParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.LostReason{}, ErrLostReasonNotFound
	}
	if err != nil {
		return db.LostReason{}, fmt.Errorf("read the lost reason: %w", err)
	}
	if err := tx.CheckExpectedVersion(r.Version); err != nil {
		return db.LostReason{}, fmt.Errorf("lost reason %s: %w", id, err)
	}
	return r, nil
}

// ReorderLostReasonsInput is the input of lost_reason.reorder.
type ReorderLostReasonsInput struct {
	LostReasonIDs []uuid.UUID `json:"lostReasonIds" minItems:"1" maxItems:"1000" nullable:"false" doc:"Every lost reason in use (not archived), each once, in the new order"`
}

// VersionOf is NoVersion: the list has no version; the reorder names every reason in use instead.
func (ReorderLostReasonsInput) VersionOf() string { return command.NoVersion }

// Validate refuses an id named twice.
func (in ReorderLostReasonsInput) Validate() error {
	if len(in.LostReasonIDs) == 0 || len(in.LostReasonIDs) > MaxReorder {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("name 1 to %d lost reasons", MaxReorder))
	}
	if err := command.CheckIDList("lostReasonIds", in.LostReasonIDs); err != nil {
		return fmt.Errorf("check lostReasonIds: %w", err)
	}
	return nil
}

// LostReasonsOutput is a list of lost reasons, in order.
type LostReasonsOutput struct {
	LostReasons []LostReason `json:"lostReasons" nullable:"false"`
}

// ReorderLostReasons puts the lost reasons in use in a new order; archived ones follow them.
var ReorderLostReasons = command.Define(command.Info{
	Name: "lost_reason.reorder", Permission: command.PermSettings,
	Summary: "Reorder the lost reasons",
}, reorderLostReasons)

func reorderLostReasons(ctx context.Context, tx command.Tx, actor *command.Actor, in ReorderLostReasonsInput) (LostReasonsOutput, []command.EntityRef, error) {
	if err := tx.Q.LockLostReasons(ctx, actor.Workspace); err != nil {
		return LostReasonsOutput{}, nil, fmt.Errorf("lock the lost reasons: %w", err)
	}
	active, err := tx.Q.ListLostReasons(ctx, db.ListLostReasonsParams{WorkspaceID: actor.Workspace})
	if err != nil {
		return LostReasonsOutput{}, nil, fmt.Errorf("read the lost reasons: %w", err)
	}
	ids := make([]uuid.UUID, len(active))
	for i := range active {
		ids[i] = active[i].ID
	}
	if !command.SameIDs(ids, in.LostReasonIDs) {
		return LostReasonsOutput{}, nil, command.Invalid(command.CodeInvalidInput, "lostReasonIds must name every lost reason in use, and only those")
	}
	err = tx.Q.ReorderLostReasons(ctx, db.ReorderLostReasonsParams{WorkspaceID: actor.Workspace, Ids: in.LostReasonIDs})
	if err != nil {
		return LostReasonsOutput{}, nil, fmt.Errorf("reorder the lost reasons: %w", err)
	}
	rows, err := tx.Q.ListLostReasons(ctx, db.ListLostReasonsParams{WorkspaceID: actor.Workspace})
	if err != nil {
		return LostReasonsOutput{}, nil, fmt.Errorf("read the lost reasons: %w", err)
	}
	out := LostReasonsOutput{LostReasons: make([]LostReason, len(rows))}
	refs := make([]command.EntityRef, len(rows))
	for i := range rows {
		out.LostReasons[i] = lostReasonFrom(&rows[i])
		refs[i] = command.EntityRef{Type: "lost_reason", ID: rows[i].ID}
	}
	return out, refs, nil
}
