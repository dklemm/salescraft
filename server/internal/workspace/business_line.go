package workspace

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Colour is one of the design system's named line colours: the web app shows a line in it (the line
// switcher, the board), in both themes.
type Colour string

// Colours are the line colours, in the order new lines take them.
var Colours = []Colour{"indigo", "blue", "cyan", "teal", "green", "lime", "amber", "orange", "tomato", "pink", "violet", "brown"}

// colourList is Colours separated by commas: the form of the enum tags of the Colour fields below,
// which TestColourEnumTagsAreColours holds to Colours.
func colourList() string {
	names := make([]string, len(Colours))
	for i, c := range Colours {
		names[i] = string(c)
	}
	return strings.Join(names, ",")
}

// Valid reports whether c is one of Colours.
func (c Colour) Valid() bool { return slices.Contains(Colours, c) }

// defaultColour is the colour a new line gets when none is chosen: the first colour no line in use
// has, else the next in turn.
func defaultColour(used []string) Colour {
	for _, c := range Colours {
		if !slices.Contains(used, string(c)) {
			return c
		}
	}
	return Colours[len(used)%len(Colours)]
}

// localeCurrencies is the currency a new line is priced in by default, by the workspace's default
// locale; EUR for the locales without an entry. Data, not a rule: the person creating the line may
// choose any currency.
var localeCurrencies = map[string]money.Code{
	"en-US": "USD", "en-GB": "GBP", "de-CH": "CHF", "sv": "SEK", "nb": "NOK", "da": "DKK",
}

// DefaultCurrency is the default currency of a new line in a workspace whose default locale is locale.
func DefaultCurrency(locale string) money.Code {
	if c, ok := localeCurrencies[locale]; ok {
		return c
	}
	return "EUR"
}

// BusinessLine is a business line as the API shows it.
type BusinessLine struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Colour          Colour     `json:"colour" enum:"indigo,blue,cyan,teal,green,lime,amber,orange,tomato,pink,violet,brown" doc:"The line's colour in the web app, one of the design system's line colours"`
	DefaultCurrency money.Code `json:"defaultCurrency" doc:"The currency the line's deals are priced in unless another is chosen"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"createdAt"`
	ArchivedAt      *time.Time `json:"archivedAt,omitempty" doc:"When the line was archived; absent while it is in use"`
}

func businessLineFrom(l *db.BusinessLine) BusinessLine {
	return BusinessLine{
		ID: l.ID, Name: l.Name, Colour: Colour(l.Colour), DefaultCurrency: money.Code(l.DefaultCurrency),
		Version: l.Version, CreatedAt: l.CreatedAt, ArchivedAt: l.ArchivedAt,
	}
}

// lineRef is the event's reference to a business line, which belongs to itself: a reader without
// access to the line never sees the event.
func lineRef(id uuid.UUID) command.EntityRef { return command.InLine("business_line", id, id) }

// checkColour refuses a colour that is not a line colour.
func checkColour(colour Colour) error {
	if !colour.Valid() {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("colour %q is not one of %s", colour, colourList()))
	}
	return nil
}

// checkCurrency refuses a currency that is not one of ISO 4217's (money.Currencies).
func checkCurrency(currency money.Code) error {
	if _, ok := currency.Exponent(); !ok {
		return command.Invalid(money.CodeUnknownCurrency, fmt.Sprintf("%q is not an ISO 4217 currency code", currency))
	}
	return nil
}

// CreateBusinessLineInput is the input of business_line.create.
type CreateBusinessLineInput struct {
	Name             string            `json:"name" minLength:"1" maxLength:"100" doc:"Unique in the workspace, whatever its case; surrounding spaces are dropped."`
	Colour           Colour            `json:"colour,omitempty" enum:"indigo,blue,cyan,teal,green,lime,amber,orange,tomato,pink,violet,brown" doc:"By default the first colour no line in use has"`
	DefaultCurrency  money.Code        `json:"defaultCurrency,omitempty" doc:"By default the usual currency of the workspace's default locale (EUR where there is no single one)"`
	PipelineTemplate pipeline.Template `json:"pipelineTemplate,omitempty" enum:"consulting,saas_sales,generic" doc:"Creates the line's first pipeline from this template, named after the line, in the same step; absent: no pipeline"`
}

// Validate refuses a blank or overlong name, an unknown colour, currency or template.
func (in CreateBusinessLineInput) Validate() error {
	if err := checkLineName("the name", in.Name); err != nil {
		return err
	}
	if in.PipelineTemplate != "" && (!in.PipelineTemplate.Valid() || in.PipelineTemplate == pipeline.TemplateEmpty) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("pipeline template %q is not consulting, saas_sales or generic", in.PipelineTemplate))
	}
	if in.Colour != "" {
		if err := checkColour(in.Colour); err != nil {
			return err
		}
	}
	if in.DefaultCurrency != "" {
		return checkCurrency(in.DefaultCurrency)
	}
	return nil
}

// CreateBusinessLine adds a business line (settings permission: owners and admins), with its first
// pipeline when a template is given (docs/assumptions/crm-core.md#a3). Members with access to all lines
// see it at once; members with a chosen set do not until it is added to theirs.
var CreateBusinessLine = command.Define(command.Info{
	Name: "business_line.create", Permission: command.PermSettings,
	Summary:     "Create a business line",
	Description: "With pipelineTemplate, the line's first pipeline is created in the same step, named after the line, its stages named in your language.",
}, createBusinessLine)

func createBusinessLine(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateBusinessLineInput) (BusinessLine, []command.EntityRef, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return BusinessLine{}, nil, fmt.Errorf("business line id: %w", err)
	}
	colour, currency, err := lineDefaults(ctx, tx, actor, in.Colour, in.DefaultCurrency)
	if err != nil {
		return BusinessLine{}, nil, err
	}
	l, err := tx.Q.CreateBusinessLine(ctx, db.CreateBusinessLineParams{
		WorkspaceID: actor.Workspace, ID: id, Name: strings.TrimSpace(in.Name), Colour: string(colour), DefaultCurrency: string(currency),
	})
	if store.UniqueViolation(err, "business_lines_name") {
		return BusinessLine{}, nil, ErrBusinessLineNameTaken
	}
	if err != nil {
		return BusinessLine{}, nil, fmt.Errorf("create the business line: %w", err)
	}
	refs := []command.EntityRef{lineRef(l.ID)}
	if in.PipelineTemplate != "" {
		_, created, err := pipeline.CreateInLockedLine(ctx, tx, actor, pipeline.NewPipeline{BusinessLine: l.ID, Name: l.Name, Template: in.PipelineTemplate})
		if err != nil {
			return BusinessLine{}, nil, fmt.Errorf("create the line's first pipeline: %w", err)
		}
		refs = append(refs, created...)
	}
	return businessLineFrom(&l), refs, nil
}

// lineDefaults are the colour and currency of a new line: those chosen, else defaultColour and the
// DefaultCurrency of the workspace's default locale.
func lineDefaults(ctx context.Context, tx command.Tx, actor *command.Actor, colour Colour, currency money.Code) (Colour, money.Code, error) {
	if colour == "" {
		used, err := tx.Q.ListBusinessLineColours(ctx, actor.Workspace)
		if err != nil {
			return "", "", fmt.Errorf("read the lines' colours: %w", err)
		}
		colour = defaultColour(used)
	}
	if currency == "" {
		w, err := tx.Q.GetWorkspace(ctx, actor.Workspace)
		if err != nil {
			return "", "", fmt.Errorf("read the workspace: %w", err)
		}
		currency = DefaultCurrency(w.DefaultLocale)
	}
	return colour, currency, nil
}

// UpdateBusinessLineInput is the input of business_line.update: the fields given change, the others stay.
type UpdateBusinessLineInput struct {
	BusinessLineID  uuid.UUID   `json:"businessLineId"`
	Name            *string     `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"Unique in the workspace, whatever its case; surrounding spaces are dropped."`
	Colour          *Colour     `json:"colour,omitempty" enum:"indigo,blue,cyan,teal,green,lime,amber,orange,tomato,pink,violet,brown"`
	DefaultCurrency *money.Code `json:"defaultCurrency,omitempty" doc:"For deals created from now on; existing deals keep their currency"`
}

// Validate refuses a blank or overlong name, an unknown colour or currency.
func (in UpdateBusinessLineInput) Validate() error {
	if in.Name != nil {
		if err := checkLineName("the name", *in.Name); err != nil {
			return err
		}
	}
	if in.Colour != nil {
		if err := checkColour(*in.Colour); err != nil {
			return err
		}
	}
	if in.DefaultCurrency != nil {
		return checkCurrency(*in.DefaultCurrency)
	}
	return nil
}

// UpdatedBusinessLine is the answer of business_line.update, .archive and .restore: the line and what
// changed.
type UpdatedBusinessLine struct {
	BusinessLine
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateBusinessLine renames a business line or changes its colour or default currency (If-Match: the
// line's version). An archived line is not changed (409 business_line_archived); restore it first.
var UpdateBusinessLine = command.Define(command.Info{
	Name: "business_line.update", Permission: command.PermSettings,
	Summary: "Change a business line",
}, updateBusinessLine)

func updateBusinessLine(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateBusinessLineInput) (UpdatedBusinessLine, []command.EntityRef, error) {
	l, err := lockLine(ctx, tx, actor, in.BusinessLineID)
	if err != nil {
		return UpdatedBusinessLine{}, nil, err
	}
	if l.ArchivedAt != nil {
		return UpdatedBusinessLine{}, nil, ErrBusinessLineArchived
	}
	before := businessLineFrom(&l)
	after := before
	if in.Name != nil {
		after.Name = strings.TrimSpace(*in.Name)
	}
	if in.Colour != nil {
		after.Colour = *in.Colour
	}
	if in.DefaultCurrency != nil {
		after.DefaultCurrency = *in.DefaultCurrency
	}
	changes := command.AddChange([]command.Change{}, "name", before.Name, after.Name)
	changes = command.AddChange(changes, "colour", before.Colour, after.Colour)
	changes = command.AddChange(changes, "defaultCurrency", before.DefaultCurrency, after.DefaultCurrency)
	if len(changes) > 0 {
		l, err = tx.Q.UpdateBusinessLine(ctx, db.UpdateBusinessLineParams{
			WorkspaceID: actor.Workspace, ID: l.ID, Name: after.Name, Colour: string(after.Colour), DefaultCurrency: string(after.DefaultCurrency),
		})
		if store.UniqueViolation(err, "business_lines_name") {
			return UpdatedBusinessLine{}, nil, ErrBusinessLineNameTaken
		}
		if err != nil {
			return UpdatedBusinessLine{}, nil, fmt.Errorf("update the business line: %w", err)
		}
	}
	return UpdatedBusinessLine{BusinessLine: businessLineFrom(&l), Changes: changes}, []command.EntityRef{lineRef(l.ID)}, nil
}

// BusinessLineInput names a business line: the input of business_line.archive and .restore.
type BusinessLineInput struct {
	BusinessLineID uuid.UUID `json:"businessLineId"`
}

// ArchiveBusinessLine archives a business line (If-Match: the line's version): its records stay, it
// leaves the line switcher and the lists of lines in use, and nothing new is added to it until it is
// restored. Archiving an archived line changes nothing.
var ArchiveBusinessLine = command.Define(command.Info{
	Name: "business_line.archive", Permission: command.PermSettings,
	Summary: "Archive a business line",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in BusinessLineInput) (UpdatedBusinessLine, []command.EntityRef, error) {
	return setArchived(ctx, tx, actor, in.BusinessLineID, true)
})

// RestoreBusinessLine restores an archived business line (If-Match: the line's version). Restoring a
// line in use changes nothing.
var RestoreBusinessLine = command.Define(command.Info{
	Name: "business_line.restore", Permission: command.PermSettings,
	Summary: "Restore an archived business line",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in BusinessLineInput) (UpdatedBusinessLine, []command.EntityRef, error) {
	return setArchived(ctx, tx, actor, in.BusinessLineID, false)
})

func setArchived(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, archive bool) (UpdatedBusinessLine, []command.EntityRef, error) {
	l, err := lockLine(ctx, tx, actor, id)
	if err != nil {
		return UpdatedBusinessLine{}, nil, err
	}
	changes := []command.Change{}
	if (l.ArchivedAt != nil) != archive {
		from := l.ArchivedAt
		if l, err = tx.Q.SetBusinessLineArchived(ctx, db.SetBusinessLineArchivedParams{WorkspaceID: actor.Workspace, ID: l.ID, Archived: archive}); err != nil {
			return UpdatedBusinessLine{}, nil, fmt.Errorf("archive or restore the business line: %w", err)
		}
		changes = append(changes, command.Change{Field: "archivedAt", From: from, To: l.ArchivedAt})
	}
	return UpdatedBusinessLine{BusinessLine: businessLineFrom(&l), Changes: changes}, []command.EntityRef{lineRef(l.ID)}, nil
}

// lockLine locks a business line the actor may see, at the version the caller read.
func lockLine(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.BusinessLine, error) {
	l, err := pipeline.LockVisibleLine(ctx, tx, actor, id)
	if err != nil {
		return db.BusinessLine{}, fmt.Errorf("business line %s: %w", id, err)
	}
	if err := tx.CheckExpectedVersion(l.Version); err != nil {
		return db.BusinessLine{}, fmt.Errorf("business line %s: %w", id, err)
	}
	return l, nil
}
