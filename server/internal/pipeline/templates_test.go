package pipeline_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Every template's stages and every starting lost reason have a name in every locale's catalogue
// (docs/SPEC.md §3.2, §5.2): not blank, not over a name's length, distinct within the template (the
// database refuses two stages of one name in a pipeline) and within the lost reasons.
func TestTemplatesAreNamedInEveryLocale(t *testing.T) {
	for _, locale := range i18n.Locales {
		for _, tmpl := range pipeline.Templates {
			seen := map[string]bool{}
			for _, s := range pipeline.StagesOf(tmpl) {
				name := message(t, locale, s.MessageKey(tmpl))
				if seen[strings.ToLower(name)] {
					t.Errorf("%s %s: two stages named %q", locale, tmpl, name)
				}
				seen[strings.ToLower(name)] = true
			}
		}
		seen := map[string]bool{}
		for _, key := range pipeline.LostReasonMessageKeys() {
			label := message(t, locale, key)
			if seen[strings.ToLower(label)] {
				t.Errorf("%s: two lost reasons labelled %q", locale, label)
			}
			seen[strings.ToLower(label)] = true
		}
	}
}

// message is the catalogue's text, checked to be a valid name.
func message(t *testing.T, locale, key string) string {
	t.Helper()
	msg, ok := i18n.Message(locale, key)
	if !ok || strings.TrimSpace(msg) == "" || msg != strings.TrimSpace(msg) || len([]rune(msg)) > pipeline.MaxName {
		t.Errorf("%s %s: %q is no name", locale, key, msg)
	}
	return msg
}

// R-3.2.5: The templates: one per motion type with five stages whose win probabilities rise from 10 % and
// stay under 100 % (won is a status, not a stage), each rotting after 1-365 days; the empty template
// has none.
func TestTemplateStages(t *testing.T) {
	motions := map[pipeline.MotionType]bool{}
	for _, tmpl := range pipeline.Templates {
		stages := pipeline.StagesOf(tmpl)
		if tmpl == pipeline.TemplateEmpty {
			if len(stages) != 0 || tmpl.Motion() != "" {
				t.Errorf("the empty template has %d stages, motion %q", len(stages), tmpl.Motion())
			}
			continue
		}
		motions[tmpl.Motion()] = true
		if len(stages) != 5 || stages[0].WinProbability != 10 {
			t.Errorf("%s: %+v", tmpl, stages)
		}
		for i, s := range stages {
			if s.WinProbability >= 100 || (i > 0 && s.WinProbability <= stages[i-1].WinProbability) {
				t.Errorf("%s: probabilities %+v do not rise below 100", tmpl, stages)
			}
			if s.RottingDays < 1 || s.RottingDays > pipeline.MaxRottingDays {
				t.Errorf("%s %s rots after %d days", tmpl, s.Key, s.RottingDays)
			}
		}
	}
	if len(motions) != len(pipeline.MotionTypes) {
		t.Errorf("templates cover motions %v, want all of %v", motions, pipeline.MotionTypes)
	}
	if pipeline.Template("kanban").Valid() || pipeline.MotionType("retail").Valid() {
		t.Error("an unknown template or motion is valid")
	}
	// StagesOf is a copy: changing it changes no template.
	s := pipeline.StagesOf(pipeline.TemplateGeneric)
	s[0].WinProbability = 99
	if pipeline.StagesOf(pipeline.TemplateGeneric)[0].WinProbability != 10 {
		t.Error("StagesOf shares the template")
	}
}

// R-3.2.5: A pipeline's stages and the starting lost reasons are written in the creating person's own locale,
// whatever the workspace's default; an actor who is no person (an agent, crmd) writes in the
// workspace's default locale. They are data from then on: renaming them is a stage.update.
func TestTemplateNamesFollowTheCreatorsLocale(t *testing.T) {
	e := newEnv(t)
	for _, locale := range i18n.Locales {
		c := e.newCast(t)
		person := e.userWithLocale(t, c.ws, locale)
		line := e.newLine(t, person, "Line")
		p := e.newPipeline(t, person, line, "Pipeline", pipeline.TemplateConsulting)
		var want []string
		for _, s := range pipeline.StagesOf(pipeline.TemplateConsulting) {
			msg, _ := i18n.Message(locale, s.MessageKey(pipeline.TemplateConsulting))
			want = append(want, msg)
		}
		if !slices.Equal(names(p.Stages), want) {
			t.Errorf("%s: stages %v, want %v", locale, names(p.Stages), want)
		}
		reasons, err := e.reader.LostReasons(t.Context(), person, false)
		if err != nil || len(reasons) != 6 {
			t.Fatalf("%s: lost reasons %+v, %v", locale, reasons, err)
		}
		if first, _ := i18n.Message(locale, "lost_reason.price"); reasons[0].Label != first {
			t.Errorf("%s: first lost reason %q, want %q", locale, reasons[0].Label, first)
		}
	}

	// An admin who is no user here (the test's actors have no user row) writes in the workspace's
	// default locale, en-US.
	c := e.newCast(t)
	out := mustRun[workspace.BusinessLine](t, e, c.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "SaaS", PipelineTemplate: pipeline.TemplateSaaSSales})
	ps, err := e.reader.Pipelines(t.Context(), c.admin, pipeline.Filter{BusinessLine: out.ID})
	if err != nil || len(ps) != 1 || !slices.Equal(names(ps[0].Stages), []string{"Qualified", "Demo", "Trial", "Proposal", "Negotiation"}) {
		t.Errorf("pipelines %+v, %v", ps, err)
	}
}

// R-3.2.5: the templates are exactly the table in docs/SPEC.md (en-US names, win probability %,
// rotting days), so the spec's claim matches the code.
func TestTemplatesMatchTheSpec(t *testing.T) {
	type stage struct {
		name             string
		probability, rot int
	}
	want := map[pipeline.Template][]stage{
		pipeline.TemplateConsulting: {{"Lead in", 10, 14}, {"Discovery", 20, 14}, {"Proposal sent", 50, 21}, {"Negotiation", 70, 14}, {"Contract sent", 90, 7}},
		pipeline.TemplateSaaSSales:  {{"Qualified", 10, 14}, {"Demo", 25, 14}, {"Trial", 40, 21}, {"Proposal", 60, 14}, {"Negotiation", 80, 14}},
		pipeline.TemplateGeneric:    {{"Qualified", 10, 14}, {"Contact made", 20, 14}, {"Meeting scheduled", 40, 14}, {"Proposal made", 60, 21}, {"Negotiation", 80, 14}},
		pipeline.TemplateEmpty:      {},
	}
	for tmpl, stages := range want {
		var got []stage
		for _, s := range pipeline.StagesOf(tmpl) {
			name, _ := i18n.Message("en-US", s.MessageKey(tmpl))
			got = append(got, stage{name, s.WinProbability, s.RottingDays})
		}
		if !slices.Equal(got, stages) {
			t.Errorf("%s: %v, want %v", tmpl, got, stages)
		}
	}
	var reasons []string
	for _, key := range pipeline.LostReasonMessageKeys() {
		msg, _ := i18n.Message("en-US", key)
		reasons = append(reasons, msg)
	}
	if want := []string{"Price", "Timing", "Chose a competitor", "No budget", "No response", "Other"}; !slices.Equal(reasons, want) {
		t.Errorf("lost reasons %v, want %v", reasons, want)
	}
}
