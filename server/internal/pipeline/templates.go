package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Template is a pipeline's starting set of stages (docs/SPEC.md §3.2): one per motion type, or none.
type Template string

// The templates.
const (
	TemplateConsulting Template = "consulting"
	TemplateSaaSSales  Template = "saas_sales"
	TemplateGeneric    Template = "generic"
	// TemplateEmpty is a pipeline without stages; its motion type must be given.
	TemplateEmpty Template = "empty"
)

// Templates are every template, TemplateEmpty last.
var Templates = []Template{TemplateConsulting, TemplateSaaSSales, TemplateGeneric, TemplateEmpty}

// Valid reports whether t is one of Templates.
func (t Template) Valid() bool { return slices.Contains(Templates, t) }

// Motion is the motion type the template's stages are made for; "" for TemplateEmpty.
func (t Template) Motion() MotionType {
	switch t {
	case TemplateConsulting:
		return MotionConsulting
	case TemplateSaaSSales:
		return MotionSaaSSales
	case TemplateGeneric:
		return MotionGeneric
	default:
		return ""
	}
}

// StageTemplate is one stage of a template: its name's key in the server's catalogue
// (i18n "pipeline.<template>.<key>"), its win probability and its rotting threshold.
type StageTemplate struct {
	Key            string
	WinProbability int
	RottingDays    int
}

// MessageKey is the catalogue key of the stage's name in template t.
func (s StageTemplate) MessageKey(t Template) string { return "pipeline." + string(t) + "." + s.Key }

// templateStages are the templates' stages, in order. Probabilities rise towards the close; the
// rotting thresholds are the days a deal may sit in the stage untouched before it is flagged.
var templateStages = map[Template][]StageTemplate{
	TemplateConsulting: {
		{"lead_in", 10, 14},
		{"discovery", 20, 14},
		{"proposal_sent", 50, 21},
		{"negotiation", 70, 14},
		{"contract_sent", 90, 7},
	},
	TemplateSaaSSales: {
		{"qualified", 10, 14},
		{"demo", 25, 14},
		{"trial", 40, 21},
		{"proposal", 60, 14},
		{"negotiation", 80, 14},
	},
	TemplateGeneric: {
		{"qualified", 10, 14},
		{"contact_made", 20, 14},
		{"meeting", 40, 14},
		{"proposal_made", 60, 21},
		{"negotiation", 80, 14},
	},
}

// StagesOf are the template's stages, in order; none for TemplateEmpty.
func StagesOf(t Template) []StageTemplate { return slices.Clone(templateStages[t]) }

// lostReasonKeys are the catalogue keys (i18n "lost_reason.<key>") of the lost reasons a workspace
// starts with (docs/assumptions/crm-core.md#a2), in order.
var lostReasonKeys = []string{"price", "timing", "competitor", "no_budget", "no_response", "other"}

// LostReasonMessageKeys are the catalogue keys of the lost reasons a workspace starts with, in order.
func LostReasonMessageKeys() []string {
	keys := make([]string, len(lostReasonKeys))
	for i, k := range lostReasonKeys {
		keys[i] = "lost_reason." + k
	}
	return keys
}

// localeOf is the locale the actor's texts are written in: a person's own locale, else (an agent,
// crmd itself) the workspace's default locale.
func localeOf(ctx context.Context, tx command.Tx, actor *command.Actor) (string, error) {
	if actor.Kind == command.ActorUser {
		u, err := tx.Q.GetUser(ctx, actor.ID)
		if err == nil {
			return u.Locale, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("read the user's locale: %w", err)
		}
	}
	w, err := tx.Q.GetWorkspace(ctx, actor.Workspace)
	if err != nil {
		return "", fmt.Errorf("read the workspace's locale: %w", err)
	}
	return w.DefaultLocale, nil
}

// message is the catalogue's text for key in the locale. A key missing from the catalogue is a bug
// the template tests catch; it fails the command rather than store a key as a name.
func message(locale, key string) (string, error) {
	msg, ok := i18n.Message(locale, key)
	if !ok {
		return "", fmt.Errorf("pipeline: the catalogue has no %s", key)
	}
	return strings.TrimSpace(msg), nil
}

// NewPipeline is a pipeline to create in a business line: from a template, with the template's motion
// type unless Motion names another (it must for TemplateEmpty).
type NewPipeline struct {
	BusinessLine uuid.UUID
	Name         string
	Template     Template
	Motion       MotionType
}

// CreateInLockedLine creates the pipeline in its business line, which the caller has locked (and
// checked to be one the actor may see and not archived), with the template's stages named in the
// actor's locale. A workspace without lost reasons gets the starting ones in the same locale, so its
// first pipeline can lose deals. It returns the pipeline and the records it created.
func CreateInLockedLine(ctx context.Context, tx command.Tx, actor *command.Actor, np NewPipeline) (Pipeline, []command.EntityRef, error) {
	motion := np.Motion
	if motion == "" {
		motion = np.Template.Motion()
	}
	if !motion.Valid() || !np.Template.Valid() {
		return Pipeline{}, nil, command.Invalid(command.CodeInvalidInput, "a pipeline needs a template and a motion type")
	}
	locale, err := localeOf(ctx, tx, actor)
	if err != nil {
		return Pipeline{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("pipeline id: %w", err)
	}
	p, err := tx.Q.CreatePipeline(ctx, db.CreatePipelineParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: np.BusinessLine, Name: strings.TrimSpace(np.Name), MotionType: string(motion),
	})
	if store.UniqueViolation(err, "pipelines_name") {
		return Pipeline{}, nil, ErrPipelineNameTaken
	}
	if err != nil {
		return Pipeline{}, nil, fmt.Errorf("create the pipeline: %w", err)
	}
	stages, refs, err := templateStagesOf(ctx, tx, &p, np.Template, locale)
	if err != nil {
		return Pipeline{}, nil, err
	}
	seeded, err := seedLostReasons(ctx, tx, actor, locale)
	if err != nil {
		return Pipeline{}, nil, err
	}
	return pipelineFrom(&p, stages), append(refs, seeded...), nil
}

// templateStagesOf adds the template's stages to the new pipeline, named in the locale, and returns
// them with the references of the pipeline and its stages.
func templateStagesOf(ctx context.Context, tx command.Tx, p *db.Pipeline, t Template, locale string) ([]db.Stage, []command.EntityRef, error) {
	refs := []command.EntityRef{command.InLine("pipeline", p.ID, p.BusinessLineID)}
	stages := make([]db.Stage, 0, len(templateStages[t]))
	for _, st := range templateStages[t] {
		name, err := message(locale, st.MessageKey(t))
		if err != nil {
			return nil, nil, err
		}
		s, err := insertStage(ctx, tx, p, name, st.WinProbability, st.RottingDays)
		if err != nil {
			return nil, nil, err
		}
		stages = append(stages, s)
		refs = append(refs, command.InLine("stage", s.ID, p.BusinessLineID))
	}
	return stages, refs, nil
}

// seedLostReasons gives a workspace that has no lost reasons yet (archived ones count) the starting
// ones, in the locale.
func seedLostReasons(ctx context.Context, tx command.Tx, actor *command.Actor, locale string) ([]command.EntityRef, error) {
	if err := tx.Q.LockLostReasons(ctx, actor.Workspace); err != nil {
		return nil, fmt.Errorf("lock the lost reasons: %w", err)
	}
	n, err := tx.Q.CountLostReasons(ctx, actor.Workspace)
	if err != nil {
		return nil, fmt.Errorf("count the lost reasons: %w", err)
	}
	if n > 0 {
		return nil, nil
	}
	refs := make([]command.EntityRef, 0, len(lostReasonKeys))
	for _, key := range LostReasonMessageKeys() {
		label, err := message(locale, key)
		if err != nil {
			return nil, err
		}
		r, err := insertLostReason(ctx, tx, actor, label)
		if err != nil {
			return nil, err
		}
		refs = append(refs, command.EntityRef{Type: "lost_reason", ID: r.ID})
	}
	return refs, nil
}
