package pipeline_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The catalogue's commands need the settings permission (docs/SPEC.md §2, R-2.1): members and agents,
// whatever their role, are refused, and a refused command writes nothing.
func TestCatalogueCommandsAreForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPipeline(t, c.owner, line, "Projects", pipeline.TemplateConsulting)
	product := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Audit"})
	agent := *c.owner
	agent.Kind = command.ActorAgent
	inputs := map[string]any{
		"product.create":      pipeline.CreateProductInput{BusinessLineID: line, Name: "X"},
		"product.update":      pipeline.UpdateProductInput{ProductID: product.ID, Name: "X"},
		"product.archive":     pipeline.ArchiveProductInput{ProductID: product.ID},
		"pipeline.create":     pipeline.CreatePipelineInput{BusinessLineID: line, Name: "X", Template: pipeline.TemplateGeneric},
		"pipeline.update":     pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "X"},
		"pipeline.archive":    pipeline.ArchivePipelineInput{PipelineID: p.ID},
		"stage.create":        pipeline.CreateStageInput{PipelineID: p.ID, Name: "X", WinProbability: 5},
		"stage.update":        pipeline.UpdateStageInput{StageID: p.Stages[0].ID},
		"stage.reorder":       pipeline.ReorderStagesInput{PipelineID: p.ID, StageIDs: ids(p.Stages)},
		"stage.delete":        pipeline.DeleteStageInput{StageID: p.Stages[0].ID},
		"lost_reason.create":  pipeline.CreateLostReasonInput{Label: "X"},
		"lost_reason.update":  pipeline.UpdateLostReasonInput{LostReasonID: uuid.Must(uuid.NewV7()), Label: "X"},
		"lost_reason.archive": pipeline.ArchiveLostReasonInput{LostReasonID: uuid.Must(uuid.NewV7())},
		"lost_reason.reorder": pipeline.ReorderLostReasonsInput{LostReasonIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}},
	}
	if len(inputs) != len(pipeline.Commands(nil)) {
		t.Fatalf("%d inputs for %d commands", len(inputs), len(pipeline.Commands(nil)))
	}
	before := e.count(t, c.ws, "events")
	for name, in := range inputs {
		for _, a := range []*command.Actor{c.member, &agent} {
			_, err := e.run(a, name, in)
			wantError(t, err, command.ErrForbidden)
		}
	}
	if after := e.count(t, c.ws, "events"); after != before {
		t.Errorf("refused commands wrote %d events", after-before)
	}
}

// R-3.2.3: products of a line in use, named uniquely, renamed at the version read, archived.
func TestProducts(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Product X")
	res, err := e.run(c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "  Insights  "})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := res.Output.(pipeline.Product)
	if p.Name != "Insights" || p.BusinessLineID != line || p.Version != 1 || p.ArchivedAt != nil {
		t.Errorf("created %+v", p)
	}
	if len(res.Entities) != 1 || res.Entities[0].Type != "product" || *res.Entities[0].BusinessLine != line {
		t.Errorf("entities %+v", res.Entities)
	}
	_, err = e.run(c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "INSIGHTS"})
	wantError(t, err, pipeline.ErrProductNameTaken)
	_, err = e.run(c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: " "})
	wantError(t, err, invalid)
	_, err = e.run(c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: uuid.Must(uuid.NewV7()), Name: "Lost"})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)

	// Renamed at the version read; a stale version is a conflict.
	up := mustRun[pipeline.UpdatedProduct](t, e, c.admin, "product.update", pipeline.UpdateProductInput{ProductID: p.ID, Name: "Signals"}, 1)
	if up.Name != "Signals" || up.Version != 2 || !slices.Equal(up.Changes, []command.Change{{Field: "name", From: "Insights", To: "Signals"}}) {
		t.Errorf("updated %+v", up)
	}
	_, err = e.run(c.admin, "product.update", pipeline.UpdateProductInput{ProductID: p.ID, Name: "Stale"}, 1)
	wantError(t, err, command.ErrConflict)
	same := mustRun[pipeline.UpdatedProduct](t, e, c.admin, "product.update", pipeline.UpdateProductInput{ProductID: p.ID, Name: "Signals"})
	if same.Version != 2 || len(same.Changes) != 0 {
		t.Errorf("an update that changes nothing: %+v", same)
	}
	other := mustRun[pipeline.Product](t, e, c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Other"})
	_, err = e.run(c.admin, "product.update", pipeline.UpdateProductInput{ProductID: other.ID, Name: "signals"})
	wantError(t, err, pipeline.ErrProductNameTaken)

	// Archived: kept, no longer listed, unchangeable, and its name free again.
	arch := mustRun[pipeline.UpdatedProduct](t, e, c.admin, "product.archive", pipeline.ArchiveProductInput{ProductID: p.ID})
	if arch.ArchivedAt == nil || len(arch.Changes) != 1 || arch.Changes[0].Field != "archivedAt" {
		t.Errorf("archived %+v", arch)
	}
	again := mustRun[pipeline.UpdatedProduct](t, e, c.admin, "product.archive", pipeline.ArchiveProductInput{ProductID: p.ID})
	if len(again.Changes) != 0 || again.Version != arch.Version {
		t.Errorf("archiving again changed %+v", again)
	}
	_, err = e.run(c.admin, "product.update", pipeline.UpdateProductInput{ProductID: p.ID, Name: "Back"})
	wantError(t, err, pipeline.ErrProductArchived)
	_, err = e.run(c.admin, "product.update", pipeline.UpdateProductInput{ProductID: uuid.Must(uuid.NewV7()), Name: "None"})
	wantError(t, err, pipeline.ErrProductNotFound)
	mustRun[pipeline.Product](t, e, c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Signals"})

	inUse, err := e.reader.Products(t.Context(), c.member, pipeline.Filter{})
	if err != nil || len(inUse) != 2 {
		t.Errorf("products in use %+v, %v", inUse, err)
	}
	all, err := e.reader.Products(t.Context(), c.member, pipeline.Filter{BusinessLine: line, Archived: true})
	if err != nil || len(all) != 3 {
		t.Errorf("all products %+v, %v", all, err)
	}
}

// R-3.2.4, R-3.2.7: pipelines from a template, after the line's others; the first brings the lost reasons.
func TestCreatePipeline(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")

	res, err := e.run(c.admin, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: " Projects ", Template: pipeline.TemplateConsulting})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := res.Output.(pipeline.Pipeline)
	if p.Name != "Projects" || p.MotionType != pipeline.MotionConsulting || p.Position != 1 || p.BusinessLineID != line {
		t.Errorf("created %+v", p)
	}
	if want := []string{"Lead in", "Discovery", "Proposal sent", "Negotiation", "Contract sent"}; !slices.Equal(names(p.Stages), want) {
		t.Errorf("stages %v, want %v", names(p.Stages), want)
	}
	if s := p.Stages[0]; s.Position != 1 || s.WinProbability != 10 || s.RottingDays != 14 || s.PipelineID != p.ID {
		t.Errorf("first stage %+v", s)
	}
	// The workspace's first pipeline brings the lost reasons; the event names them all.
	reasons, err := e.reader.LostReasons(t.Context(), c.member, false)
	if err != nil || len(reasons) != 6 || reasons[0].Label != "Price" || reasons[5].Label != "Other" {
		t.Errorf("lost reasons %+v, %v", reasons, err)
	}
	if len(res.Entities) != 1+5+6 || res.Entities[0].Type != "pipeline" || res.Entities[1].Type != "stage" || res.Entities[11].Type != "lost_reason" {
		t.Errorf("entities %+v", res.Entities)
	}

	// The second pipeline comes after the first, and brings no more lost reasons. The empty template
	// has no stages; a template's stages may serve another motion.
	empty := mustRun[pipeline.Pipeline](t, e, c.admin, "pipeline.create", pipeline.CreatePipelineInput{
		BusinessLineID: line, Name: "Retainers", Template: pipeline.TemplateEmpty, MotionType: pipeline.MotionConsulting,
	})
	if empty.Position != 2 || len(empty.Stages) != 0 || empty.Stages == nil || empty.MotionType != pipeline.MotionConsulting {
		t.Errorf("empty pipeline %+v", empty)
	}
	mixed := mustRun[pipeline.Pipeline](t, e, c.admin, "pipeline.create", pipeline.CreatePipelineInput{
		BusinessLineID: line, Name: "Licences", Template: pipeline.TemplateSaaSSales, MotionType: pipeline.MotionGeneric,
	})
	if mixed.MotionType != pipeline.MotionGeneric || len(mixed.Stages) != 5 || mixed.Position != 3 {
		t.Errorf("mixed pipeline %+v", mixed)
	}
	if n := e.count(t, c.ws, "lost_reasons"); n != 6 {
		t.Errorf("%d lost reasons after three pipelines", n)
	}

	for _, in := range []pipeline.CreatePipelineInput{
		{BusinessLineID: line, Name: "No motion", Template: pipeline.TemplateEmpty},
		{BusinessLineID: line, Name: "Odd", Template: "kanban"},
		{BusinessLineID: line, Name: "Odd", Template: pipeline.TemplateGeneric, MotionType: "retail"},
		{BusinessLineID: line, Name: "", Template: pipeline.TemplateGeneric},
	} {
		_, err = e.run(c.admin, "pipeline.create", in)
		wantError(t, err, invalid)
	}
	_, err = e.run(c.admin, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: "PROJECTS", Template: pipeline.TemplateGeneric})
	wantError(t, err, pipeline.ErrPipelineNameTaken)
	_, err = e.run(c.admin, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: uuid.Must(uuid.NewV7()), Name: "X", Template: pipeline.TemplateGeneric})
	wantError(t, err, pipeline.ErrBusinessLineNotFound)

	// Pipelines of an archived line are kept, but none is added to it.
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: line})
	_, err = e.run(c.admin, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: "Late", Template: pipeline.TemplateGeneric})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	_, err = e.run(c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Late"})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
}

// Two pipelines created in a line at once take distinct positions (the line's lock serialises them).
func TestConcurrentPipelinesTakeDistinctPositions(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = e.run(c.owner, "pipeline.create", pipeline.CreatePipelineInput{
				BusinessLineID: line, Name: "Pipeline " + uuid.NewString(), Template: pipeline.TemplateGeneric,
			})
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	ps, err := e.reader.Pipelines(t.Context(), c.owner, pipeline.Filter{BusinessLine: line})
	if err != nil || len(ps) != 4 {
		t.Fatalf("pipelines %+v, %v", ps, err)
	}
	for i, p := range ps {
		if p.Position != i+1 {
			t.Errorf("pipeline %d at position %d", i, p.Position)
		}
	}
	if n := e.count(t, c.ws, "lost_reasons"); n != 6 {
		t.Errorf("%d lost reasons, want the 6 seeded once", n)
	}
}

// R-3.2.4: renamed at the version read; archived, a pipeline and its stages are frozen.
func TestUpdateAndArchivePipeline(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPipeline(t, c.owner, line, "Projects", pipeline.TemplateGeneric)
	e.newPipeline(t, c.owner, line, "Other", pipeline.TemplateEmpty)

	up := mustRun[pipeline.UpdatedPipeline](t, e, c.admin, "pipeline.update", pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "Engagements"}, p.Version)
	if up.Name != "Engagements" || up.Version != p.Version+1 || len(up.Stages) != 5 || up.Changes[0] != (command.Change{Field: "name", From: "Projects", To: "Engagements"}) {
		t.Errorf("updated %+v", up)
	}
	_, err := e.run(c.admin, "pipeline.update", pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "Stale"}, p.Version)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.admin, "pipeline.update", pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "other"})
	wantError(t, err, pipeline.ErrPipelineNameTaken)
	_, err = e.run(c.admin, "pipeline.update", pipeline.UpdatePipelineInput{PipelineID: uuid.Must(uuid.NewV7()), Name: "X"})
	wantError(t, err, pipeline.ErrPipelineNotFound)

	arch := mustRun[pipeline.UpdatedPipeline](t, e, c.admin, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: p.ID})
	if arch.ArchivedAt == nil || len(arch.Changes) != 1 {
		t.Errorf("archived %+v", arch)
	}
	if again := mustRun[pipeline.UpdatedPipeline](t, e, c.admin, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: p.ID}); len(again.Changes) != 0 {
		t.Errorf("archiving again changed %+v", again.Changes)
	}
	// An archived pipeline and its stages are frozen.
	_, err = e.run(c.admin, "pipeline.update", pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "Back"})
	wantError(t, err, pipeline.ErrPipelineArchived)
	_, err = e.run(c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "New", WinProbability: 5})
	wantError(t, err, pipeline.ErrPipelineArchived)
	_, err = e.run(c.admin, "stage.update", pipeline.UpdateStageInput{StageID: p.Stages[0].ID, WinProbability: new(5)})
	wantError(t, err, pipeline.ErrPipelineArchived)

	inUse, err := e.reader.Pipelines(t.Context(), c.member, pipeline.Filter{})
	if err != nil || len(inUse) != 1 || inUse[0].Name != "Other" {
		t.Errorf("pipelines in use %+v, %v", inUse, err)
	}
	all, err := e.reader.Pipelines(t.Context(), c.member, pipeline.Filter{Archived: true})
	if err != nil || len(all) != 2 || len(all[0].Stages) != 5 || all[0].ArchivedAt == nil {
		t.Errorf("all pipelines %+v, %v", all, err)
	}
}

// R-3.2.6: stages added, changed, reordered and deleted, each at the version it names.
func TestStages(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPipeline(t, c.owner, line, "Projects", pipeline.TemplateEmpty)

	// Added at the end, at the pipeline's version; each change of the stage list versions the pipeline.
	res, err := e.run(c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: " Lead in ", WinProbability: 10}, p.Version)
	if err != nil {
		t.Fatal(err)
	}
	created, _ := res.Output.(pipeline.StageCreated)
	if created.Stage.Name != "Lead in" || created.Stage.Position != 1 || created.Stage.RottingDays != 0 || created.Pipeline.Version != p.Version+1 {
		t.Errorf("created %+v", created)
	}
	if len(res.Entities) != 2 || res.Entities[1].Type != "stage" || *res.Entities[1].BusinessLine != line {
		t.Errorf("entities %+v", res.Entities)
	}
	_, err = e.run(c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "Late", WinProbability: 10}, p.Version)
	wantError(t, err, command.ErrConflict)
	won := mustRun[pipeline.StageCreated](t, e, c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "Contract", WinProbability: 90, RottingDays: 7})
	mid := mustRun[pipeline.StageCreated](t, e, c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "Proposal", WinProbability: 50})
	if won.Stage.Position != 2 || won.Stage.RottingDays != 7 || mid.Stage.Position != 3 {
		t.Errorf("positions %d, %d", won.Stage.Position, mid.Stage.Position)
	}
	_, err = e.run(c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "lead IN", WinProbability: 10})
	wantError(t, err, pipeline.ErrStageNameTaken)
	for _, in := range []pipeline.CreateStageInput{
		{PipelineID: p.ID, Name: "Over", WinProbability: 101},
		{PipelineID: p.ID, Name: "Under", WinProbability: -1},
		{PipelineID: p.ID, Name: "Slow", WinProbability: 5, RottingDays: 366},
		{PipelineID: p.ID, Name: "Back", WinProbability: 5, RottingDays: -1},
	} {
		_, err = e.run(c.admin, "stage.create", in)
		wantError(t, err, invalid)
	}
	_, err = e.run(c.admin, "stage.create", pipeline.CreateStageInput{PipelineID: uuid.Must(uuid.NewV7()), Name: "X", WinProbability: 1})
	wantError(t, err, pipeline.ErrPipelineNotFound)

	// Updated field by field, at the stage's version; 0 days: never rots.
	up := mustRun[pipeline.UpdatedStage](t, e, c.admin, "stage.update", pipeline.UpdateStageInput{StageID: won.Stage.ID, RottingDays: new(0), WinProbability: new(95)}, won.Stage.Version)
	want := []command.Change{{Field: "winProbability", From: 90, To: 95}, {Field: "rottingDays", From: 7, To: 0}}
	if up.Name != "Contract" || up.RottingDays != 0 || up.WinProbability != 95 || !slices.Equal(up.Changes, want) {
		t.Errorf("updated %+v", up)
	}
	_, err = e.run(c.admin, "stage.update", pipeline.UpdateStageInput{StageID: won.Stage.ID, Name: new("Stale")}, won.Stage.Version)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.admin, "stage.update", pipeline.UpdateStageInput{StageID: won.Stage.ID, Name: new("proposal")})
	wantError(t, err, pipeline.ErrStageNameTaken)
	_, err = e.run(c.admin, "stage.update", pipeline.UpdateStageInput{StageID: won.Stage.ID, Name: new(" ")})
	wantError(t, err, invalid)
	_, err = e.run(c.admin, "stage.update", pipeline.UpdateStageInput{StageID: uuid.Must(uuid.NewV7()), Name: new("X")})
	wantError(t, err, pipeline.ErrStageNotFound)

	// R-3.2.6: the pipeline's version is raised by every change to its stages, a stage.update too, so a
	// reorder names the version read after the update, not mid.Pipeline's.
	current := e.pipeline(t, c.admin, line, p.ID)
	if current.Version != mid.Pipeline.Version+1 || current.Stages[1].WinProbability != 95 {
		t.Errorf("after stage.update the pipeline is %+v, want version %d", current, mid.Pipeline.Version+1)
	}
	if again := mustRun[pipeline.UpdatedStage](t, e, c.admin, "stage.update", pipeline.UpdateStageInput{StageID: won.Stage.ID, WinProbability: new(95)}); len(again.Changes) != 0 {
		t.Errorf("an update that changes nothing: %+v", again)
	}
	if unchanged := e.pipeline(t, c.admin, line, p.ID); unchanged.Version != current.Version {
		t.Errorf("an update that changes nothing raised the pipeline's version to %d", unchanged.Version)
	}
	// Reordered as a whole, at the pipeline's version.
	order := []uuid.UUID{mid.Stage.ID, created.Stage.ID, won.Stage.ID}
	re := mustRun[pipeline.Pipeline](t, e, c.admin, "stage.reorder", pipeline.ReorderStagesInput{PipelineID: p.ID, StageIDs: order}, current.Version)
	if !slices.Equal(ids(re.Stages), order) || re.Stages[2].Position != 3 || re.Version != current.Version+1 {
		t.Errorf("reordered %+v", re)
	}
	for _, bad := range [][]uuid.UUID{
		{mid.Stage.ID, created.Stage.ID},
		{mid.Stage.ID, created.Stage.ID, won.Stage.ID, uuid.Must(uuid.NewV7())},
		{mid.Stage.ID, mid.Stage.ID, won.Stage.ID},
		{},
	} {
		_, err = e.run(c.admin, "stage.reorder", pipeline.ReorderStagesInput{PipelineID: p.ID, StageIDs: bad})
		wantError(t, err, invalid)
	}

	// Deleted, closing the gap; the deals (none yet) go to the stage named, of the same pipeline.
	other := e.newPipeline(t, c.owner, line, "Other", pipeline.TemplateGeneric)
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: created.Stage.ID, MoveDealsTo: &other.Stages[0].ID})
	wantError(t, err, invalid)
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: created.Stage.ID, MoveDealsTo: &created.Stage.ID})
	wantError(t, err, invalid)
	missing := uuid.Must(uuid.NewV7())
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: created.Stage.ID, MoveDealsTo: &missing})
	wantError(t, err, invalid)
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: created.Stage.ID}, created.Stage.Version+5)
	wantError(t, err, command.ErrConflict)
	after := mustRun[pipeline.Pipeline](t, e, c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: created.Stage.ID, MoveDealsTo: &mid.Stage.ID})
	if !slices.Equal(names(after.Stages), []string{"Proposal", "Contract"}) || after.Stages[1].Position != 2 {
		t.Errorf("after delete %+v", after.Stages)
	}
	if !slices.Equal(*e.moved, [][2]uuid.UUID{{created.Stage.ID, mid.Stage.ID}}) {
		t.Errorf("deals mover asked for %v", *e.moved)
	}
	mustRun[pipeline.Pipeline](t, e, c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: won.Stage.ID})
	if len(*e.moved) != 1 {
		t.Errorf("deleting without moveDealsTo moved deals: %v", *e.moved)
	}
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: won.Stage.ID})
	wantError(t, err, pipeline.ErrStageNotFound)
}

// R-3.2.1: an archived line is not changed until business_line.restore, and neither are its products,
// pipelines and stages (assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md, review
// finding server-crm#1). Every command on them answers business_line_archived, and works again once
// the line is restored.
func TestArchivedLineFreezesItsCatalogue(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPipeline(t, c.owner, line, "Projects", pipeline.TemplateGeneric)
	product := mustRun[pipeline.Product](t, e, c.admin, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Audit"})
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: line})

	stage := p.Stages[0].ID
	reversed := ids(p.Stages)
	slices.Reverse(reversed)
	for name, in := range map[string]any{
		"product.create":   pipeline.CreateProductInput{BusinessLineID: line, Name: "New"},
		"product.update":   pipeline.UpdateProductInput{ProductID: product.ID, Name: "Renamed"},
		"product.archive":  pipeline.ArchiveProductInput{ProductID: product.ID},
		"pipeline.create":  pipeline.CreatePipelineInput{BusinessLineID: line, Name: "New", Template: pipeline.TemplateGeneric},
		"pipeline.update":  pipeline.UpdatePipelineInput{PipelineID: p.ID, Name: "Renamed"},
		"pipeline.archive": pipeline.ArchivePipelineInput{PipelineID: p.ID},
		"stage.create":     pipeline.CreateStageInput{PipelineID: p.ID, Name: "New", WinProbability: 5},
		"stage.update":     pipeline.UpdateStageInput{StageID: stage, WinProbability: new(5)},
		"stage.reorder":    pipeline.ReorderStagesInput{PipelineID: p.ID, StageIDs: reversed},
		"stage.delete":     pipeline.DeleteStageInput{StageID: stage},
	} {
		_, err := e.run(c.admin, name, in)
		if !errors.Is(err, pipeline.ErrBusinessLineArchived) {
			t.Errorf("%s on an archived line: %v, want business_line_archived", name, err)
		}
	}
	after := e.pipeline(t, c.admin, line, p.ID)
	if after.Name != "Projects" || after.Version != p.Version || after.ArchivedAt != nil || !slices.Equal(ids(after.Stages), ids(p.Stages)) {
		t.Errorf("the pipeline of an archived line changed: %+v", after)
	}

	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: line})
	mustRun[pipeline.UpdatedProduct](t, e, c.admin, "product.update", pipeline.UpdateProductInput{ProductID: product.ID, Name: "Renamed"})
	mustRun[pipeline.UpdatedStage](t, e, c.admin, "stage.update", pipeline.UpdateStageInput{StageID: stage, WinProbability: new(5)})
}

// R-3.2.6: a stage that holds deals is not deleted without moveDealsTo (409 stage_has_deals), and
// stays. Until the deals migration exists, a table of the test's own refers to the stage as deals do;
// the deals task replaces it with a real deal.
func TestStageWithDealsIsNotDeleted(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line := e.newLine(t, c.owner, "Consulting")
	p := e.newPipeline(t, c.owner, line, "Projects", pipeline.TemplateGeneric)
	stage := p.Stages[0].ID
	su := e.db.Superuser(t)
	_, err := su.Exec(t.Context(), `CREATE TABLE test_stage_deals (
		workspace_id uuid NOT NULL, stage_id uuid NOT NULL,
		FOREIGN KEY (workspace_id, stage_id) REFERENCES stages (workspace_id, id))`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = su.Exec(t.Context(), `INSERT INTO test_stage_deals VALUES ($1, $2)`, c.ws, stage); err != nil {
		t.Fatal(err)
	}
	_, err = e.run(c.admin, "stage.delete", pipeline.DeleteStageInput{StageID: stage})
	wantError(t, err, pipeline.ErrStageHasDeals)
	if after := e.pipeline(t, c.admin, line, p.ID); !slices.Equal(ids(after.Stages), ids(p.Stages)) || after.Version != p.Version {
		t.Errorf("a refused stage.delete changed the pipeline: %+v", after)
	}
}

// R-3.2.7: the workspace's lost reasons, added, relabelled, archived and reordered.
func TestLostReasons(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	price := mustRun[pipeline.LostReason](t, e, c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: " Price "})
	timing := mustRun[pipeline.LostReason](t, e, c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: "Timing"})
	if price.Label != "Price" || price.Position != 1 || timing.Position != 2 {
		t.Errorf("created %+v, %+v", price, timing)
	}
	// A workspace that has lost reasons keeps them: its first pipeline adds none.
	e.newPipeline(t, c.owner, e.newLine(t, c.owner, "Consulting"), "Projects", pipeline.TemplateGeneric)
	if n := e.count(t, c.ws, "lost_reasons"); n != 2 {
		t.Errorf("%d lost reasons, want the 2 created", n)
	}
	_, err := e.run(c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: "PRICE"})
	wantError(t, err, pipeline.ErrLostReasonLabelTaken)
	_, err = e.run(c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: ""})
	wantError(t, err, invalid)

	up := mustRun[pipeline.UpdatedLostReason](t, e, c.admin, "lost_reason.update", pipeline.UpdateLostReasonInput{LostReasonID: price.ID, Label: "Too expensive"}, 1)
	if up.Label != "Too expensive" || up.Version != 2 || len(up.Changes) != 1 {
		t.Errorf("updated %+v", up)
	}
	_, err = e.run(c.admin, "lost_reason.update", pipeline.UpdateLostReasonInput{LostReasonID: price.ID, Label: "Stale"}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.admin, "lost_reason.update", pipeline.UpdateLostReasonInput{LostReasonID: timing.ID, Label: "too EXPENSIVE"})
	wantError(t, err, pipeline.ErrLostReasonLabelTaken)
	_, err = e.run(c.admin, "lost_reason.update", pipeline.UpdateLostReasonInput{LostReasonID: uuid.Must(uuid.NewV7()), Label: "X"})
	wantError(t, err, pipeline.ErrLostReasonNotFound)

	// Reordered: the reasons in use, all of them; archived ones follow.
	third := mustRun[pipeline.LostReason](t, e, c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: "No budget"})
	mustRun[pipeline.UpdatedLostReason](t, e, c.admin, "lost_reason.archive", pipeline.ArchiveLostReasonInput{LostReasonID: timing.ID})
	if again := mustRun[pipeline.UpdatedLostReason](t, e, c.admin, "lost_reason.archive", pipeline.ArchiveLostReasonInput{LostReasonID: timing.ID}); len(again.Changes) != 0 {
		t.Errorf("archiving again changed %+v", again.Changes)
	}
	_, err = e.run(c.admin, "lost_reason.update", pipeline.UpdateLostReasonInput{LostReasonID: timing.ID, Label: "Later"})
	wantError(t, err, pipeline.ErrLostReasonArchived)
	_, err = e.run(c.admin, "lost_reason.reorder", pipeline.ReorderLostReasonsInput{LostReasonIDs: []uuid.UUID{third.ID, price.ID, timing.ID}})
	wantError(t, err, invalid)
	_, err = e.run(c.admin, "lost_reason.reorder", pipeline.ReorderLostReasonsInput{LostReasonIDs: []uuid.UUID{third.ID, third.ID}})
	wantError(t, err, invalid)
	re := mustRun[pipeline.LostReasonsOutput](t, e, c.admin, "lost_reason.reorder", pipeline.ReorderLostReasonsInput{LostReasonIDs: []uuid.UUID{third.ID, price.ID}})
	if len(re.LostReasons) != 2 || re.LostReasons[0].ID != third.ID || re.LostReasons[1].Position != 2 {
		t.Errorf("reordered %+v", re)
	}
	all, err := e.reader.LostReasons(t.Context(), c.member, true)
	if err != nil || len(all) != 3 || all[2].ID != timing.ID || all[2].Position != 3 || all[2].ArchivedAt == nil {
		t.Errorf("all lost reasons %+v, %v", all, err)
	}
	// The archived label is free again.
	mustRun[pipeline.LostReason](t, e, c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: "Timing"})
}

// R-3.2.7: an archived reason goes after the reasons in use even when the ids the reorder was checked
// against still name it, as they do when lost_reason.archive commits between lost_reason.reorder's
// check and its update.
func TestReorderPutsArchivedLostReasonsLast(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	var rs []pipeline.LostReason
	for _, l := range []string{"A", "B", "C"} {
		rs = append(rs, mustRun[pipeline.LostReason](t, e, c.admin, "lost_reason.create", pipeline.CreateLostReasonInput{Label: l}))
	}
	mustRun[pipeline.UpdatedLostReason](t, e, c.admin, "lost_reason.archive", pipeline.ArchiveLostReasonInput{LostReasonID: rs[1].ID})
	stale := []uuid.UUID{rs[2].ID, rs[1].ID, rs[0].ID}
	err := e.store.WithTenant(t.Context(), c.ws, func(q *db.Queries, _ pgx.Tx) error {
		return q.ReorderLostReasons(t.Context(), db.ReorderLostReasonsParams{WorkspaceID: c.ws, Ids: stale})
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err := e.reader.LostReasons(t.Context(), c.member, true)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(all))
	for i, r := range all {
		got[i] = r.Label
	}
	if want := []string{"C", "A", "B"}; !slices.Equal(got, want) {
		t.Errorf("lost reasons %v, want %v (the archived B last)", got, want)
	}
}

// R-2.6: a member with chosen lines sees only those lines' products and pipelines; lost reasons are
// the workspace's. Another workspace's catalogue is never seen.
func TestCatalogueQueriesFollowLineAccess(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	mine, theirs := e.newLine(t, c.owner, "Mine"), e.newLine(t, c.owner, "Theirs")
	for _, line := range []uuid.UUID{mine, theirs} {
		e.newPipeline(t, c.owner, line, "Sales", pipeline.TemplateGeneric)
		mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "App"})
	}
	other := e.newCast(t)
	e.newPipeline(t, other.owner, e.newLine(t, other.owner, "Elsewhere"), "Sales", pipeline.TemplateGeneric)

	member := restricted(c.ws, mine)
	ps, err := e.reader.Pipelines(t.Context(), member, pipeline.Filter{})
	if err != nil || len(ps) != 1 || ps[0].BusinessLineID != mine || len(ps[0].Stages) != 5 {
		t.Errorf("pipelines %+v, %v", ps, err)
	}
	if hidden, herr := e.reader.Pipelines(t.Context(), member, pipeline.Filter{BusinessLine: theirs}); herr != nil || len(hidden) != 0 {
		t.Errorf("pipelines of a hidden line %+v, %v", hidden, herr)
	}
	prods, err := e.reader.Products(t.Context(), member, pipeline.Filter{})
	if err != nil || len(prods) != 1 || prods[0].BusinessLineID != mine {
		t.Errorf("products %+v, %v", prods, err)
	}
	none := restricted(c.ws)
	if seen, nerr := e.reader.Pipelines(t.Context(), none, pipeline.Filter{}); nerr != nil || len(seen) != 0 {
		t.Errorf("a member without lines sees pipelines %+v, %v", seen, nerr)
	}
	if rs, rerr := e.reader.LostReasons(t.Context(), member, false); rerr != nil || len(rs) != 6 {
		t.Errorf("lost reasons %d, %v", len(rs), rerr)
	}
	ownerView, err := e.reader.Pipelines(t.Context(), c.owner, pipeline.Filter{})
	if err != nil || len(ownerView) != 2 {
		t.Errorf("the owner sees %d pipelines, %v", len(ownerView), err)
	}
	if _, err := e.reader.Pipelines(t.Context(), nil, pipeline.Filter{}); err == nil {
		t.Error("a query without an actor ran")
	}
}
