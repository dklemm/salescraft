package search_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// seedSQL fills the workspace ($1), one statement each, with the sizes .agents/review-context.md
// expects: 50,000 people, each with an email address and a phone number, 10,000 organisations, each
// with a domain, 5,000 deals copied from the template deal ($2), and 10,000 leads in the template
// deal's line, one each of the first 10,000 people, titled after them (inbound leads can be the
// largest table a workspace has). Names come from 40 first names and 40 surnames.
var seedSQL = []string{
	`
WITH names AS (
    SELECT g,
           (ARRAY['Anna','John','Maria','Peter','Laura','Jonas','Sofia','Lukas','Emma','Noah','Mia','Elias','Lea','Finn',
                  'Clara','Ben','Hanna','Paul','Lena','Felix','Sara','Jan','Nina','Tom','Eva','Max','Julia','Leon','Ida',
                  'Oskar','Alma','Erik','Ella','Hugo','Vera','Adam','Ronja','Liam','Elin','Matteo'])[g % 40 + 1] AS first,
           (ARRAY['Smith','Berg','Muller','Rossi','Martin','Jensen','Garcia','Virtanen','Bakker','Larsen','Schmid',
                  'Dubois','Nilsson','Fischer','Weber','Moreau','Hansen','Korhonen','Visser','Romano','Wagner','Lopez',
                  'Andersson','Becker','Lambert','Olsen','Nieminen','Jansen','Ricci','Koch','Bernard','Johansson',
                  'Hoffmann','Fernandez','Pedersen','Laine','Peeters','Greco','Richter','Petit'])[(g / 40) % 40 + 1] AS last
    FROM generate_series(1, 50000) g
), people_rows AS (
    INSERT INTO people (workspace_id, id, name, created_by_kind)
    SELECT $1, uuidv7(), first || ' ' || last || ' ' || g, 'system' FROM names
    RETURNING id, name
), numbered AS (
    SELECT id, row_number() OVER () AS g, lower(replace(name, ' ', '.')) AS local FROM people_rows
), emails AS (
    INSERT INTO person_emails (workspace_id, person_id, email, position)
    SELECT $1, id, local || '@mail' || (g % 500) || '.example', 1 FROM numbered
)
INSERT INTO person_phones (workspace_id, person_id, position, label, number)
SELECT $1, id, 1, 'work', '+41 44 ' || lpad(g::text, 7, '0') FROM numbered`,
	`WITH orgs AS (
    INSERT INTO organisations (workspace_id, id, name, created_by_kind)
    SELECT $1, uuidv7(), (ARRAY['Acme','Globex','Initech','Umbrella','Hooli','Stark','Wayne','Tyrell','Cyberdyne','Soylent'])[g % 10 + 1]
                         || ' ' || (ARRAY['Consulting','Software','Labs','Group','Systems','Partners','Media','Logistics'])[(g / 10) % 8 + 1]
                         || ' ' || g, 'system'
    FROM generate_series(1, 10000) g
    RETURNING id
)
INSERT INTO organisation_domains (workspace_id, organisation_id, domain, position)
SELECT $1, id, 'org' || row_number() OVER () || '.example', 1 FROM orgs`,
	`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, amount_minor, rank,
                   created_by_kind)
SELECT d.workspace_id, uuidv7(), d.business_line_id, d.pipeline_id, d.stage_id, d.motion_type,
       (ARRAY['Website relaunch','Platform migration','Annual licence','Pilot','Support retainer'])[g % 5 + 1] || ' ' || g,
       d.currency, d.amount_minor, g || 'r', 'system'
FROM deals d, generate_series(1, 5000) g
WHERE d.workspace_id = $1 AND d.id = $2`,
	`INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, created_by_kind)
SELECT $1, uuidv7(), d.business_line_id,
       (ARRAY['Webinar','Trade fair','Website form','Free trial','Referral'])[p.g % 5 + 1] || ' ' || p.name, 'ingest', p.id, 'system'
FROM deals d, (SELECT id, name, row_number() OVER (ORDER BY id) AS g FROM people WHERE workspace_id = $1 ORDER BY id LIMIT 10000) p
WHERE d.workspace_id = $1 AND d.id = $2`,
}

// templated is how many of seedSQL's statements, the last ones, also take the template deal ($2).
const templated = 2

// BenchmarkSearch runs a search, as the command palette does on each keystroke, in a workspace of the
// expected size, for terms of 1, 2, 3 and 10 characters: the API budget is 300 ms at p95
// (.agents/review-context.md). Run with go test -bench Search ./internal/search/. On the development
// machine (2026-12-15) each term takes 200-270 ms for people, organisations and deals together, and
// 235-295 ms with the leads as well; while one or two letters still matched anywhere in a field, "a"
// took 650 ms for the people alone (search.MinAnywhere).
func BenchmarkSearch(b *testing.B) {
	e := newEnv(b)
	ws, owner := e.newWorkspace(b)
	_, pipe := e.lineWithPipeline(b, owner, "Consulting")
	template := mustRun[deal.Deal](b, e, owner, "deal.create", deal.CreateDealInput{PipelineID: pipe, Title: "Template"})
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		for i, stmt := range seedSQL {
			args := []any{ws}
			if i >= len(seedSQL)-templated {
				args = append(args, template.ID)
			}
			if _, xerr := tx.Exec(context.Background(), stmt, args...); xerr != nil {
				return xerr
			}
		}
		return nil
	})
	if err != nil {
		b.Fatalf("seed: %v", err)
	}
	// The statistics autovacuum would gather on a live database, so the plans are the real ones.
	if _, err = e.owner.Exec(b.Context(), "ANALYZE"); err != nil {
		b.Fatalf("analyze: %v", err)
	}
	for _, term := range []string{"a", "an", "ann", "anna smith"} {
		b.Run(term, func(b *testing.B) {
			for b.Loop() {
				e.find(b, owner, term)
			}
		})
	}
}
