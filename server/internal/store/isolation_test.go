package store_test

// The cross-tenant isolation test, generated from the catalog: every table in the database is either
// a tenant table (it has workspace_id, or is workspaces itself, keyed by id) or listed in globalTables.
// Every tenant table must have a fixture below, the standard row-level security, and pass the same
// checks: a transaction for workspace A sees only A's rows, changes only A's rows, and can neither
// insert a row of B nor move a row to B. A new tenant table without a fixture fails this test
// (CLAUDE.md "Tenancy": every tenant table has a cross-tenant isolation test).

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// parents are the rows of other tenant tables a fixture's row refers to, by table.
type parents map[string]uuid.UUID

// fixture inserts one row of its table for a workspace. parents inserts the rows of other tenant tables
// that row needs, through a transaction scoped to that workspace; insert then inserts the row itself.
// The cross-tenant insert check creates the parents in workspace B, scoped to B, and only the row of
// the table under test from a transaction scoped to A, so its refusal comes from that table's own
// policy. For workspaces itself insert creates the workspace with that id.
type fixture struct {
	parents func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error)
	insert  func(ctx context.Context, q *db.Queries, tx pgx.Tx, workspace uuid.UUID, p parents) error
}

// noParents is the parents of a row that refers to no other tenant row.
func noParents(context.Context, *db.Queries, uuid.UUID) (parents, error) { return parents{}, nil }

// fixtures has one entry per tenant table. Add one with each migration that adds a tenant table.
var fixtures = map[string]fixture{
	"workspaces": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		return createWorkspace(ctx, q, workspace)
	}},
	"events": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := insertEvent(ctx, q, workspace)
		return err
	}},
	"idempotency_keys": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			event, err := insertEvent(ctx, q, workspace)
			return parents{"events": event}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			now := time.Now()
			_, err := q.InsertIdempotencyKey(ctx, db.InsertIdempotencyKeyParams{
				WorkspaceID: workspace, ActorKind: "user", ActorID: uuid.Must(uuid.NewV7()), Key: "fixture",
				Command: "test.fixture", RequestHash: make([]byte, 32), EventID: p["events"], Result: []byte("{}"),
				Entities: []byte("[]"), CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
			return err
		},
	},
	"business_lines": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := insertBusinessLine(ctx, q, workspace)
		return err
	}},
	"memberships": {
		parents: func(ctx context.Context, q *db.Queries, _ uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			return parents{"users": user}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateMembership(ctx, db.CreateMembershipParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), UserID: p["users"], Role: "member", AllLines: false,
			})
			return err
		},
	},
	"membership_lines": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			if err != nil {
				return nil, err
			}
			m, err := q.CreateMembership(ctx, db.CreateMembershipParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), UserID: user, Role: "member", AllLines: false,
			})
			if err != nil {
				return nil, err
			}
			line, err := insertBusinessLine(ctx, q, workspace)
			return parents{"memberships": m.ID, "business_lines": line}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertMembershipLines(ctx, db.InsertMembershipLinesParams{
				WorkspaceID: workspace, MembershipID: p["memberships"], Lines: []uuid.UUID{p["business_lines"]},
			})
		},
	},
	"invites": {
		parents: func(ctx context.Context, q *db.Queries, _ uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			return parents{"users": user}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := insertInvite(ctx, q, workspace, p["users"])
			return err
		},
	},
	"invite_lines": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			if err != nil {
				return nil, err
			}
			invite, err := insertInvite(ctx, q, workspace, user)
			if err != nil {
				return nil, err
			}
			line, err := insertBusinessLine(ctx, q, workspace)
			return parents{"invites": invite, "business_lines": line}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertInviteLines(ctx, db.InsertInviteLinesParams{
				WorkspaceID: workspace, InviteID: p["invites"], Lines: []uuid.UUID{p["business_lines"]},
			})
		},
	},
	"products": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateProduct(ctx, db.CreateProductParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], Name: "Product",
			})
			return err
		},
	},
	"ingest_keys": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			line, err := insertBusinessLine(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			product, err := q.CreateProduct(ctx, db.CreateProductParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: line, Name: "Product " + uuid.NewString(),
			})
			return parents{"products": product.ID}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateIngestKey(ctx, db.CreateIngestKeyParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ProductID: p["products"], Name: "Key",
				Salt: randomHash(), SecretHint: "abcd", CreatedByKind: "system",
			})
			return err
		},
	},
	"agents": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := insertAgent(ctx, q, workspace)
		return err
	}},
	"agent_lines": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			agent, err := insertAgent(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			line, err := insertBusinessLine(ctx, q, workspace)
			return parents{"agents": agent, "business_lines": line}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertAgentLines(ctx, db.InsertAgentLinesParams{WorkspaceID: workspace, AgentID: p["agents"], Lines: []uuid.UUID{p["business_lines"]}})
		},
	},
	"outreach_settings": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		return q.SetOutreachRuleSet(ctx, db.SetOutreachRuleSetParams{WorkspaceID: workspace, RuleSet: "default", Version: 1})
	}},
	"outreach_verified_countries": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := q.InsertOutreachVerifiedCountry(ctx, db.InsertOutreachVerifiedCountryParams{
			WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), Country: "FR", Note: "Checked", VerifiedByKind: "system",
		})
		return err
	}},
	"outreach_workspace_rules": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		id := uuid.Must(uuid.NewV7())
		_, err := q.InsertOutreachWorkspaceRule(ctx, db.InsertOutreachWorkspaceRuleParams{
			WorkspaceID: workspace, ID: id, Key: "rule-" + id.String(), Channels: []string{"sms"}, CreatedByKind: "system",
		})
		return err
	}},
	"agent_policies": {
		parents: agentParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.UpsertAgentPolicy(ctx, db.UpsertAgentPolicyParams{WorkspaceID: workspace, AgentID: p["agents"], Command: "deal.move", Policy: "auto"})
		},
	},
	"agent_tokens": {
		parents: agentParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateAgentToken(ctx, db.CreateAgentTokenParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), AgentID: p["agents"], Name: "Token", Scopes: []string{"crm:read"},
				TokenHash: randomHash(), TokenHint: "abcd", CreatedByKind: "system", ExpiresAt: time.Now().Add(time.Hour),
			})
			return err
		},
	},
	"oidc_providers": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := q.InsertOIDCProvider(ctx, db.InsertOIDCProviderParams{
			WorkspaceID: workspace, DisplayName: "Acme SSO", Issuer: "https://idp.example/realms/acme", ClientID: "crm",
			ClientSecretSealed: []byte("sealed"), AllowedDomains: []string{"acme.example"}, NewcomerLines: []uuid.UUID{},
		})
		return err
	}},
	"blocked_members": {
		parents: func(ctx context.Context, q *db.Queries, _ uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			return parents{"users": user}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			reason := "left the team"
			return q.BlockMember(ctx, db.BlockMemberParams{WorkspaceID: workspace, UserID: p["users"], BlockedAt: time.Now(), Reason: &reason})
		},
	},
	"oauth_clients": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
			WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ClientName: "Client", RedirectUris: []string{"https://client.example/cb"},
		})
		return err
	}},
	"oauth_requests": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		now := time.Now()
		_, err := q.CreateOAuthRequest(ctx, db.CreateOAuthRequestParams{
			WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ClientID: "https://client.example/meta", ClientKind: "metadata_document",
			ClientName: "Client", RedirectUri: "https://client.example/cb", Scopes: []string{"crm:read"}, CodeChallenge: oauthChallenge,
			Resource: "https://acme.crm.test/mcp", CreatedAt: now, ExpiresAt: now.Add(time.Minute),
		})
		return err
	}},
	"oauth_grants": {
		parents: agentParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := insertOAuthGrant(ctx, q, workspace, p["agents"])
			return err
		},
	},
	"oauth_codes": {
		parents: oauthGrantParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			now := time.Now()
			return q.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), GrantID: p["oauth_grants"], CodeHash: randomHash(), CodeChallenge: oauthChallenge,
				RedirectUri: "https://client.example/cb", Resource: "https://acme.crm.test/mcp", CreatedAt: now, ExpiresAt: now.Add(time.Minute),
			})
		},
	},
	"oauth_tokens": {
		parents: oauthGrantParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			now := time.Now()
			return q.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), GrantID: p["oauth_grants"], Kind: "access", TokenHash: randomHash(),
				Resource: "https://acme.crm.test/mcp", Scopes: []string{"crm:read"}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
		},
	},
	"proposals": {
		parents: agentParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			now := time.Now()
			return q.InsertProposal(ctx, db.InsertProposalParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), AgentID: p["agents"], Command: "deal.move", Input: []byte("{}"),
				BusinessLines: []uuid.UUID{}, Preview: []byte(`{"result":{},"entities":[]}`), CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
		},
	},
	"insights": {
		parents: agentParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertInsight(ctx, db.InsertInsightParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), AgentID: p["agents"], Title: "Pipeline review", ScopeType: "workspace",
				BusinessLines: []uuid.UUID{}, Severity: "info", Suggestions: []byte("[]"),
			})
		},
	},
	"capture_tokens": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateCaptureToken(ctx, db.CreateCaptureTokenParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], Name: "Form",
				TokenHash: randomHash(), TokenHint: "abcd", CreatedByKind: "system",
			})
			return err
		},
	},
	"imports": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			line := p["business_lines"]
			_, err := q.CreateImport(ctx, db.CreateImportParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), Kind: "leads", BusinessLineID: &line, FileName: "leads.csv",
				Content: []byte("email\nada@example.com\n"), ContentSha256: randomHash(), SizeBytes: 24, Encoding: "utf-8", Delimiter: ",",
				Header: []string{"email"}, RowCount: 1, CreatedByKind: "system", ExpiresAt: time.Now().Add(time.Hour),
			})
			return err
		},
	},
	"pipelines": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := insertPipeline(ctx, q, workspace, p["business_lines"])
			return err
		},
	},
	"stages": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			line, err := insertBusinessLine(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			pipeline, err := insertPipeline(ctx, q, workspace, line)
			return parents{"pipelines": pipeline}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateStage(ctx, db.CreateStageParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), PipelineID: p["pipelines"], Name: "Stage " + uuid.NewString(), WinProbability: 50,
			})
			return err
		},
	},
	"lost_reasons": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := q.CreateLostReason(ctx, db.CreateLostReasonParams{WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), Label: "Reason " + uuid.NewString()})
		return err
	}},
	"custom_field_defs": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			line := p["business_lines"]
			_, err := q.CreateCustomField(ctx, db.CreateCustomFieldParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), EntityType: "deal", BusinessLineID: &line,
				Key: "f" + strings.ReplaceAll(uuid.NewString(), "-", ""), Label: "Field " + uuid.NewString(), Type: "single_select",
				Options: []byte(`[{"key":"a","label":"A"}]`),
			})
			return err
		},
	},
	"organisations": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := insertOrganisation(ctx, q, workspace)
		return err
	}},
	"organisation_domains": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			org, err := insertOrganisation(ctx, q, workspace)
			return parents{"organisations": org}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertOrganisationDomains(ctx, db.InsertOrganisationDomainsParams{
				WorkspaceID: workspace, OrganisationID: p["organisations"], Domains: []string{uniqueLabel() + ".example"},
			})
		},
	},
	"people": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		_, err := insertPerson(ctx, q, workspace)
		return err
	}},
	"person_emails": {
		parents: personParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertPersonEmails(ctx, db.InsertPersonEmailsParams{
				WorkspaceID: workspace, PersonID: p["people"], Emails: []string{uniqueLabel() + "@example.com"},
			})
		},
	},
	"person_phones": {
		parents: personParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertPersonPhones(ctx, db.InsertPersonPhonesParams{
				WorkspaceID: workspace, PersonID: p["people"], Labels: []string{"work"}, Numbers: []string{"+41 44 000 00 00"},
			})
		},
	},
	"person_organisations": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			person, err := insertPerson(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			org, err := insertOrganisation(ctx, q, workspace)
			return parents{"people": person, "organisations": org}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.UpsertPersonOrganisation(ctx, db.UpsertPersonOrganisationParams{
				WorkspaceID: workspace, PersonID: p["people"], OrganisationID: p["organisations"], IsPrimary: true,
			})
			return err
		},
	},
	"relationships": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			person, err := insertPerson(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			line, err := insertBusinessLine(ctx, q, workspace)
			return parents{"people": person, "business_lines": line}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			person := p["people"]
			_, err := q.CreateRelationship(ctx, db.CreateRelationshipParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], PersonID: &person,
				Status: "prospect", ContactBasis: "cold", Tags: []string{}, Custom: []byte("{}"), CreatedByKind: "system",
			})
			return err
		},
	},
	"deals": {parents: dealParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
		_, err := insertDeal(ctx, q, workspace, p)
		return err
	}},
	"deal_people": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			p, err := dealParents(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			if p["deals"], err = insertDeal(ctx, q, workspace, p); err != nil {
				return nil, err
			}
			p["people"], err = insertPerson(ctx, q, workspace)
			return p, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.UpsertDealPerson(ctx, db.UpsertDealPersonParams{WorkspaceID: workspace, DealID: p["deals"], PersonID: p["people"], Role: "champion"})
			return err
		},
	},
	"deal_stage_changes": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			p, err := dealParents(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			p["deals"], err = insertDeal(ctx, q, workspace, p)
			return p, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertStageChanges(ctx, db.InsertStageChangesParams{
				WorkspaceID: workspace, Ids: []uuid.UUID{uuid.Must(uuid.NewV7())}, DealIds: []uuid.UUID{p["deals"]},
				ToStageID: p["stages"], ActorKind: "system",
			})
		},
	},
	"activity_types": {parents: noParents, insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, _ parents) error {
		id := uuid.Must(uuid.NewV7())
		_, err := q.CreateActivityType(ctx, db.CreateActivityTypeParams{
			WorkspaceID: workspace, ID: id, Key: "k" + strings.ReplaceAll(id.String(), "-", "")[:20], Label: "Type " + id.String(),
		})
		return err
	}},
	"activities": {
		parents: linkParents,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			deal, person, line := p["deals"], p["people"], p["business_lines"]
			_, err := q.CreateActivity(ctx, db.CreateActivityParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), Type: "call", Subject: "Call", DueAt: new(time.Now()),
				DealID: &deal, PersonID: &person, BusinessLineID: &line, CreatedByKind: "system",
			})
			return err
		},
	},
	"notes": {
		parents: linkParents,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			deal, person, line := p["deals"], p["people"], p["business_lines"]
			_, err := q.CreateNote(ctx, db.CreateNoteParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), Body: "Note", DealID: &deal, PersonID: &person,
				BusinessLineID: &line, AuthorKind: "system",
			})
			return err
		},
	},
	"event_lines": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			event, err := insertEvent(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			line, err := insertBusinessLine(ctx, q, workspace)
			return parents{"events": event, "business_lines": line}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertEventLines(ctx, db.InsertEventLinesParams{
				WorkspaceID: workspace, EventID: p["events"], Lines: []uuid.UUID{p["business_lines"]},
			})
		},
	},
	"event_outreach_overrides": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			event, err := insertEvent(ctx, q, workspace)
			return parents{"events": event}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			return q.InsertEventOutreachOverride(ctx, db.InsertEventOutreachOverrideParams{
				WorkspaceID: workspace, EventID: p["events"], Reason: "The contact asked us to call back", Rules: []string{"DACH-cold-email"},
			})
		},
	},
	"prospect_lists": {
		parents: lineParent,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := insertProspectList(ctx, q, workspace, p["business_lines"])
			return err
		},
	},
	"prospect_list_members": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			line, err := insertBusinessLine(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			list, err := insertProspectList(ctx, q, workspace, line)
			if err != nil {
				return nil, err
			}
			person, err := insertPerson(ctx, q, workspace)
			return parents{"prospect_lists": list, "people": person}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.InsertProspectListPeople(ctx, db.InsertProspectListPeopleParams{
				WorkspaceID: workspace, ListID: p["prospect_lists"], Ids: []uuid.UUID{uuid.Must(uuid.NewV7())},
				PersonIds: []uuid.UUID{p["people"]}, AddedByKind: "system",
			})
			return err
		},
	},
	"outreach_drafts": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			line, err := insertBusinessLine(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			person, err := insertPerson(ctx, q, workspace)
			return parents{"business_lines": line, "people": person}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			person := p["people"]
			_, err := q.InsertOutreachDraft(ctx, db.InsertOutreachDraftParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], PersonID: &person,
				Channel: "email", Subject: "Hello", Body: "A draft", CreatedByKind: "system",
			})
			return err
		},
	},
	"leads": {
		parents: func(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
			line, err := insertBusinessLine(ctx, q, workspace)
			if err != nil {
				return nil, err
			}
			person, err := insertPerson(ctx, q, workspace)
			return parents{"business_lines": line, "people": person}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			person := p["people"]
			_, err := q.CreateLead(ctx, db.CreateLeadParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], Title: "Lead", Source: "manual",
				PersonID: &person, Attribution: []byte("{}"), Tags: []string{}, Custom: []byte("{}"), CreatedByKind: "system",
			})
			return err
		},
	},
	"product_users": {
		parents: productUserParents,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreateProductUser(ctx, db.CreateProductUserParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ProductID: p["products"], ExternalUserID: uniqueLabel(), PersonID: p["people"],
			})
			return err
		},
	},
	"signals": {
		parents: signalParents,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.InsertSignal(ctx, db.InsertSignalParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ProductID: p["products"], PersonID: p["people"], LeadID: p["leads"],
				Type: "signup", ExternalEventID: uniqueLabel(), Properties: []byte("{}"), OccurredAt: time.Now(), IngestKeyID: p["ingest_keys"],
			})
			return err
		},
	},
	"pql_rules": {
		parents: productUserParents,
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			_, err := q.CreatePqlRule(ctx, db.CreatePqlRuleParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], ProductID: p["products"], Name: "Rule",
				Score: 50, Conditions: []byte(`[{"kind":"event","type":"activated"}]`), Active: true, CreatedByKind: "system",
			})
			return err
		},
	},
	"password_tokens": {
		parents: func(ctx context.Context, q *db.Queries, _ uuid.UUID) (parents, error) {
			user, err := insertUser(ctx, q)
			return parents{"users": user}, err
		},
		insert: func(ctx context.Context, q *db.Queries, _ pgx.Tx, workspace uuid.UUID, p parents) error {
			now := time.Now()
			return q.InsertPasswordToken(ctx, db.InsertPasswordTokenParams{
				WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), UserID: p["users"], Purpose: "reset",
				TokenHash: randomHash(), CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
		},
	},
}

// productUserParents are the rows a product user needs: a line, a product of it and a person.
func productUserParents(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	line, err := insertBusinessLine(ctx, q, workspace)
	if err != nil {
		return nil, err
	}
	product, err := q.CreateProduct(ctx, db.CreateProductParams{
		WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: line, Name: "Product " + uuid.NewString(),
	})
	if err != nil {
		return nil, err
	}
	person, err := insertPerson(ctx, q, workspace)
	return parents{"business_lines": line, "products": product.ID, "people": person}, err
}

// signalParents are the rows a signal needs: a product user's, an ingest key of the product and the
// person's lead of it.
func signalParents(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	p, err := productUserParents(ctx, q, workspace)
	if err != nil {
		return nil, err
	}
	key, err := q.CreateIngestKey(ctx, db.CreateIngestKeyParams{
		WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), ProductID: p["products"], Name: "Key", Salt: randomHash(), SecretHint: "abcd", CreatedByKind: "system",
	})
	if err != nil {
		return nil, err
	}
	person, product := p["people"], p["products"]
	l, err := q.CreateIngestLead(ctx, db.CreateIngestLeadParams{
		WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), BusinessLineID: p["business_lines"], Title: "Lead",
		PersonID: &person, ProductID: &product, CreatedByKind: "system",
	})
	p["ingest_keys"], p["leads"] = key.ID, l.ID
	return p, err
}

// randomHash is a token hash for a fixture: 32 random bytes.
func randomHash() []byte {
	id1, id2 := uuid.Must(uuid.NewRandom()), uuid.Must(uuid.NewRandom())
	return append(id1[:], id2[:]...)
}

// insertInvite inserts an invite to the member role (chosen lines) and returns its id.
func insertInvite(ctx context.Context, q *db.Queries, workspace, invitedBy uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	now := time.Now()
	_, err := q.InsertInvite(ctx, db.InsertInviteParams{
		WorkspaceID: workspace, ID: id, Email: id.String() + "@example.com", Role: "member", AllLines: false,
		TokenHash: randomHash(), InvitedBy: invitedBy, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	})
	return id, err
}

// insertBusinessLine inserts a business line with a unique name in the workspace and returns its id.
func insertBusinessLine(ctx context.Context, q *db.Queries, workspace uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreateBusinessLine(ctx, db.CreateBusinessLineParams{
		WorkspaceID: workspace, ID: id, Name: "Line " + id.String(), Colour: "indigo", DefaultCurrency: "EUR",
	})
	return id, err
}

// insertProspectList inserts an email prospect list with a unique name in the line and returns its id.
func insertProspectList(ctx context.Context, q *db.Queries, workspace, line uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreateProspectList(ctx, db.CreateProspectListParams{
		WorkspaceID: workspace, ID: id, BusinessLineID: line, Name: "List " + id.String(), Channel: "email", CreatedByKind: "system",
	})
	return id, err
}

// insertAgent inserts an agent with all lines and a unique name and returns its id.
func insertAgent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreateAgent(ctx, db.CreateAgentParams{WorkspaceID: workspace, ID: id, Name: "Agent " + id.String(), AllLines: true, CreatedByKind: "system"})
	return id, err
}

// agentParent is the parents of a row of an agent: the agent.
func agentParent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	agent, err := insertAgent(ctx, q, workspace)
	return parents{"agents": agent}, err
}

// oauthChallenge is a PKCE S256 challenge: 43 base64url characters.
const oauthChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"

// insertOAuthGrant inserts a grant of the agent to a client and returns its id.
func insertOAuthGrant(ctx context.Context, q *db.Queries, workspace, agent uuid.UUID) (uuid.UUID, error) {
	g, err := q.CreateOAuthGrant(ctx, db.CreateOAuthGrantParams{
		WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), AgentID: agent, ClientID: "https://client.example/meta", ClientKind: "metadata_document",
		ClientName: "Client", RedirectUri: "https://client.example/cb", Scopes: []string{"crm:read"}, CreatedByKind: "system",
	})
	return g.ID, err
}

// oauthGrantParent is the parents of a row of an OAuth grant: a new agent and a grant of it.
func oauthGrantParent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	agent, err := insertAgent(ctx, q, workspace)
	if err != nil {
		return nil, err
	}
	grant, err := insertOAuthGrant(ctx, q, workspace, agent)
	return parents{"agents": agent, "oauth_grants": grant}, err
}

// lineParent is the parents of a row of a business line: a new line.
func lineParent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	line, err := insertBusinessLine(ctx, q, workspace)
	return parents{"business_lines": line}, err
}

// insertPipeline inserts a pipeline with a unique name in the line and returns its id.
func insertPipeline(ctx context.Context, q *db.Queries, workspace, line uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreatePipeline(ctx, db.CreatePipelineParams{
		WorkspaceID: workspace, ID: id, BusinessLineID: line, Name: "Pipeline " + id.String(), MotionType: "generic",
	})
	return id, err
}

// insertOrganisation inserts an organisation in the workspace and returns its id.
func insertOrganisation(ctx context.Context, q *db.Queries, workspace uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreateOrganisation(ctx, db.CreateOrganisationParams{
		WorkspaceID: workspace, ID: id, Name: "Organisation", Custom: []byte("{}"), CreatedByKind: "system",
	})
	return id, err
}

// insertPerson inserts a person in the workspace and returns their id.
func insertPerson(ctx context.Context, q *db.Queries, workspace uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreatePerson(ctx, db.CreatePersonParams{
		WorkspaceID: workspace, ID: id, Name: "Person", Custom: []byte("{}"), CreatedByKind: "system",
	})
	return id, err
}

// personParent is the parents of a row of a person: a new person.
func personParent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	person, err := insertPerson(ctx, q, workspace)
	return parents{"people": person}, err
}

// dealParents are the rows a deal needs: a line, a pipeline of it and a stage of that.
func dealParents(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	line, err := insertBusinessLine(ctx, q, workspace)
	if err != nil {
		return nil, err
	}
	pipeline, err := insertPipeline(ctx, q, workspace, line)
	if err != nil {
		return nil, err
	}
	stage, err := q.CreateStage(ctx, db.CreateStageParams{
		WorkspaceID: workspace, ID: uuid.Must(uuid.NewV7()), PipelineID: pipeline, Name: "Stage", WinProbability: 50,
	})
	return parents{"business_lines": line, "pipelines": pipeline, "stages": stage.ID}, err
}

// linkParents are the records an activity or a note is linked to: a deal (with its line) and a person.
func linkParents(ctx context.Context, q *db.Queries, workspace uuid.UUID) (parents, error) {
	p, err := dealParents(ctx, q, workspace)
	if err != nil {
		return nil, err
	}
	if p["deals"], err = insertDeal(ctx, q, workspace, p); err != nil {
		return nil, err
	}
	p["people"], err = insertPerson(ctx, q, workspace)
	return p, err
}

// insertDeal inserts a generic deal in the stage of dealParents and returns its id.
func insertDeal(ctx context.Context, q *db.Queries, workspace uuid.UUID, p parents) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.CreateDeal(ctx, db.CreateDealParams{
		WorkspaceID: workspace, ID: id, BusinessLineID: p["business_lines"], PipelineID: p["pipelines"], StageID: p["stages"],
		MotionType: "generic", Title: "Deal", Currency: "EUR", Tags: []string{}, Custom: []byte("{}"), Rank: "i", CreatedByKind: "system",
	})
	return id, err
}

// uniqueLabel is a domain label (or an email's local part) unique for the test run.
func uniqueLabel() string { return "u" + strings.ReplaceAll(uuid.NewString(), "-", "") }

// insertUser inserts a user (a global row) and returns its id.
func insertUser(ctx context.Context, q *db.Queries) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := q.InsertUserIfNew(ctx, db.InsertUserIfNewParams{ID: id, Email: id.String() + "@example.com", Locale: "en-US"})
	return id, err
}

// run inserts the fixture's parents and row for the workspace, in one transaction scoped to it.
func (f fixture) run(ctx context.Context, q *db.Queries, tx pgx.Tx, workspace uuid.UUID) error {
	p, err := f.parents(ctx, q, workspace)
	if err != nil {
		return err
	}
	return f.insert(ctx, q, tx, workspace, p)
}

// insertEvent inserts an event in the workspace and returns its id.
func insertEvent(ctx context.Context, q *db.Queries, workspace uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	return id, q.InsertEvent(ctx, db.InsertEventParams{
		WorkspaceID: workspace, ID: id, ActorKind: "system", ActorID: uuid.Nil, Command: "test.fixture",
		Arguments: []byte("{}"), Entities: []byte("[]"), Result: []byte("{}"),
	})
}

// fixtureFor returns the table's fixture, failing the test when it has none.
func fixtureFor(t *testing.T, name string) fixture {
	t.Helper()
	f, ok := fixtures[name]
	if !ok {
		t.Fatalf("tenant table %s has no fixture: register one in isolation_test.go", name)
	}
	return f
}

// globalTables are the tables without row-level security: users and the session lookup, which only
// WithGlobal uses, and the reference data the CRM ships, which the app role only reads. Each needs a reason. A global table may name a workspace (workspace_id) when it is read
// before the request's workspace is known; its queries then match the workspace themselves, and a test
// of its own shows that.
var globalTables = map[string]string{
	"users": "a person signs in once and belongs to workspaces through memberships (docs/SPEC.md §1, §4.4)",
	"sessions": "a session is found by its token before anything else about the request is known; the lookup names the host's workspace too, " +
		"so a session of A is never valid on B (auth TestSessionOfAnotherWorkspaceIsRejected), and a password reset ends a user's sessions in every workspace",
	"user_identities": "a provider's (issuer, subject) belongs to a person, like users: the callback finds the user by it before the person is known, " +
		"and a person linked once signs in to each of their workspaces with it (docs/SPEC.md R-4.5.27); a session still names the host's workspace (oidc TestProviderSessionOfAnotherWorkspace)",
	"workspace_slugs": "the directory that resolves a request's host to its workspace, read before the workspace is known: slug and id only, " +
		"written only by the trigger on workspaces (auth TestWorkspaceDirectory)",
	// Reference data the CRM ships, the same for every workspace: seeded by migration 25, read-only to
	// the app role (TestGlobalReferenceDataIsReadOnly), read by outreach_decide in tenant transactions.
	"outreach_rule_sets": "the outreach rule sets the CRM ships (docs/SPEC.md §3.14), the same for every workspace; read-only to the app",
	"outreach_rules":     "the rules of the rule sets the CRM ships (docs/SPEC.md §3.14), the same for every workspace; read-only to the app",
	"country_tlds":       "the country-code TLDs and the countries they hint at (docs/SPEC.md §3.14), the same for every workspace; read-only to the app",
}

// referenceTables are the global tables the app role may only read.
var referenceTables = []string{"outreach_rule_sets", "outreach_rules", "country_tlds"}

// The CRM's reference data is the same for every workspace, so no workspace may change it: the app
// role may read it and nothing else.
func TestGlobalReferenceDataIsReadOnly(t *testing.T) {
	_, d := newStore(t)
	for _, name := range referenceTables {
		tbl := table{name: name}
		if !privileged(t, d, tbl, "SELECT") {
			t.Errorf("%s: the app role cannot read it", name)
		}
		for _, p := range []string{"INSERT", "UPDATE", "DELETE", "TRUNCATE"} {
			if privileged(t, d, tbl, p) {
				t.Errorf("%s: the app role holds %s", name, p)
			}
		}
		if col := updatableColumn(t, d, tbl); col != "" {
			t.Errorf("%s: the app role may update %s", name, col)
		}
	}
}

// notAppTables are the tables of the migration tooling, which the app role has no access to.
var notAppTables = map[string]bool{"goose_db_version": true}

// table is a tenant table and the column that names its workspace.
type table struct {
	name string
	key  string // workspace_id, or id for workspaces
}

func (t table) ident() string    { return pgx.Identifier{t.name}.Sanitize() }
func (t table) keyIdent() string { return pgx.Identifier{t.key}.Sanitize() }

// tenantTables lists the tenant tables from the catalog, failing the test on a table that is neither a
// tenant table nor a known global one.
func tenantTables(t *testing.T, d *testutil.DB) []table {
	t.Helper()
	rows, err := d.Owner.Query(t.Context(), `
		SELECT c.relname,
		       CASE WHEN EXISTS (SELECT FROM pg_attribute a
		                         WHERE a.attrelid = c.oid AND a.attname = 'workspace_id' AND NOT a.attisdropped)
		            THEN 'workspace_id'
		            WHEN c.relname = 'workspaces' THEN 'id'
		            ELSE '' END
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND NOT c.relispartition
		ORDER BY c.relname`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var all []table
	for rows.Next() {
		var tbl table
		if err := rows.Scan(&tbl.name, &tbl.key); err != nil {
			t.Fatal(err)
		}
		all = append(all, tbl)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var tenant []table
	for _, tbl := range all {
		switch _, global := globalTables[tbl.name]; {
		case global:
		case tbl.key != "":
			tenant = append(tenant, tbl)
		case !notAppTables[tbl.name]:
			t.Errorf("table %s has no workspace_id and is not in globalTables: every table is tenant data or declared global", tbl.name)
		}
	}
	if len(tenant) == 0 {
		t.Fatal("no tenant tables found")
	}
	return tenant
}

func TestEveryTenantTableHasAFixture(t *testing.T) {
	_, d := newStore(t)
	listed := map[string]bool{}
	for _, tbl := range tenantTables(t, d) {
		listed[tbl.name] = true
		if _, ok := fixtures[tbl.name]; !ok {
			t.Errorf("tenant table %s has no fixture: register one in isolation_test.go", tbl.name)
		}
	}
	for name := range fixtures {
		if !listed[name] {
			t.Errorf("fixture %s names no tenant table", name)
		}
	}
	var exists []string
	rows, err := d.Owner.Query(t.Context(), "SELECT relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relkind = 'r'")
	if err != nil {
		t.Fatal(err)
	}
	if exists, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	for name := range globalTables {
		if !slices.Contains(exists, name) {
			t.Errorf("globalTables lists %s, which does not exist", name)
		}
	}
}

// Every tenant table has the standard row-level security, and no other policy that could widen it.
func TestEveryTenantTableHasTheStandardPolicy(t *testing.T) {
	_, d := newStore(t)
	for _, tbl := range tenantTables(t, d) {
		var enabled, forced bool
		if err := d.Owner.QueryRow(t.Context(),
			"SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass", tbl.name,
		).Scan(&enabled, &forced); err != nil {
			t.Fatal(err)
		}
		if !enabled || !forced {
			t.Errorf("%s: row level security enabled %v, forced %v; want both", tbl.name, enabled, forced)
		}

		rows, err := d.Owner.Query(t.Context(), `
			SELECT policyname, permissive, roles::text[], cmd, coalesce(qual, ''), coalesce(with_check, '')
			FROM pg_policies WHERE schemaname = 'public' AND tablename = $1`, tbl.name)
		if err != nil {
			t.Fatal(err)
		}
		type policy struct {
			name, permissive string
			roles            []string
			cmd, qual, check string
		}
		var policies []policy
		for rows.Next() {
			var p policy
			if err := rows.Scan(&p.name, &p.permissive, &p.roles, &p.cmd, &p.qual, &p.check); err != nil {
				t.Fatal(err)
			}
			policies = append(policies, p)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		want := "(" + tbl.key + " = app_current_workspace())"
		if len(policies) != 1 {
			t.Errorf("%s has %d policies, want exactly tenant_isolation: %+v", tbl.name, len(policies), policies)
			continue
		}
		p := policies[0]
		if p.name != "tenant_isolation" || p.permissive != "PERMISSIVE" || p.cmd != "ALL" ||
			len(p.roles) != 1 || p.roles[0] != "public" || p.qual != want || p.check != want {
			t.Errorf("%s: policy %+v, want tenant_isolation for ALL to public with USING and WITH CHECK %s", tbl.name, p, want)
		}
	}
}

// seedTenantRows gives workspaces a and b (already created) a row in every other tenant table.
func seedTenantRows(t *testing.T, s *store.Store, tables []table, a, b uuid.UUID) {
	t.Helper()
	for _, tbl := range tables {
		if tbl.key == "id" {
			continue // the workspaces themselves
		}
		f := fixtureFor(t, tbl.name)
		for _, w := range []uuid.UUID{a, b} {
			err := s.WithTenant(t.Context(), w, func(q *db.Queries, tx pgx.Tx) error {
				return f.run(t.Context(), q, tx, w)
			})
			if err != nil {
				t.Fatalf("fixture %s: %v", tbl.name, err)
			}
		}
	}
}

// assertRowsPerWorkspace checks that each workspace sees rows of its own in every tenant table, and
// no others.
func assertRowsPerWorkspace(t *testing.T, s *store.Store, tables []table, workspaces ...uuid.UUID) {
	t.Helper()
	for _, w := range workspaces {
		err := s.WithTenant(t.Context(), w, func(_ *db.Queries, tx pgx.Tx) error {
			for _, tbl := range tables {
				var all, own int
				err := tx.QueryRow(t.Context(),
					"SELECT count(*), count(*) FILTER (WHERE "+tbl.keyIdent()+" = $1) FROM "+tbl.ident(), w,
				).Scan(&all, &own)
				if err != nil {
					return err
				}
				if own == 0 || all != own {
					t.Errorf("workspace %s sees %d rows of %s, %d of them its own; want only its own, at least one", w, all, tbl.name, own)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("count rows: %v", err)
		}
	}
}

func TestTenantIsolation(t *testing.T) {
	s, d := newStore(t)
	tables := tenantTables(t, d)
	// Tables the app role may update only some columns of are still probed for cross-tenant updates
	// (has_table_privilege does not see a column grant): workspace A cannot revoke B's ingest keys.
	for name, cols := range map[string][]string{
		"ingest_keys": {"revoked_at", "last_used_at"}, "capture_tokens": {"name", "revoked_at", "last_used_at"}, "product_users": {"person_id"},
		"signals": {"person_id", "lead_id"}, "pql_rules": {"name", "score", "conditions", "active", "version", "updated_at", "deleted_at"},
		"imports": {"content", "status", "result", "updated_at", "version"}, "agent_tokens": {"revoked_at", "last_used_at"},
	} {
		if col := updatableColumn(t, d, table{name: name, key: "workspace_id"}); !slices.Contains(cols, col) {
			t.Errorf("%s: probed through column %q, want one of %v", name, col, cols)
		}
	}
	a, b := newWorkspace(t, s), newWorkspace(t, s)
	seedTenantRows(t, s, tables, a, b)
	assertRowsPerWorkspace(t, s, tables, a, b)

	for _, tbl := range tables {
		t.Run(tbl.name, func(t *testing.T) {
			f := fixtureFor(t, tbl.name)
			assertWritesStayInWorkspace(t, s, d, tbl, a, b)

			// B's parent rows exist, made in B; only the row under test comes from A.
			var bParents parents
			err := s.WithTenant(t.Context(), b, func(q *db.Queries, _ pgx.Tx) error {
				var perr error
				bParents, perr = f.parents(t.Context(), q, b)
				return perr
			})
			if err != nil {
				t.Fatalf("parents of %s in B: %v", tbl.name, err)
			}
			err = s.WithTenant(t.Context(), a, func(q *db.Queries, tx pgx.Tx) error {
				return f.insert(t.Context(), q, tx, b, bParents)
			})
			wantCode(t, err, insufficientPrivilege, "workspace A inserting a row of B into "+tbl.name)

			if updatableColumn(t, d, tbl) == tbl.key {
				err = execIn(t, s, a, "UPDATE "+tbl.ident()+" SET "+tbl.keyIdent()+" = $1 WHERE "+tbl.keyIdent()+" = $2", b, a)
				wantCode(t, err, insufficientPrivilege, "workspace A moving its rows of "+tbl.name+" to B")
			}
		})
	}
	// B's rows came through all of A's attempts.
	assertRowsPerWorkspace(t, s, tables, a, b)
}

// assertWritesStayInWorkspace checks, for the writes the app role is granted, that workspace a changes
// its own rows and none of b's.
func assertWritesStayInWorkspace(t *testing.T, s *store.Store, d *testutil.DB, tbl table, a, b uuid.UUID) {
	t.Helper()
	type write struct {
		privilege, sql string
	}
	var writes []write
	// A table the app role may update only some columns of (ingest_keys: revoked_at, last_used_at) is
	// probed through one of them, so a cross-tenant revoke is checked as any update is.
	if col := updatableColumn(t, d, tbl); col != "" {
		c := pgx.Identifier{col}.Sanitize()
		writes = append(writes, write{"UPDATE", "UPDATE " + tbl.ident() + " SET " + c + " = " + c + " WHERE " + tbl.keyIdent() + " = $1"})
	}
	if privileged(t, d, tbl, "DELETE") {
		writes = append(writes, write{"DELETE", "DELETE FROM " + tbl.ident() + " WHERE " + tbl.keyIdent() + " = $1"})
	}
	for _, w := range writes {
		err := s.WithTenant(t.Context(), a, func(_ *db.Queries, tx pgx.Tx) error {
			tag, err := tx.Exec(t.Context(), w.sql, b)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("workspace A changed %d rows of B in %s: %s", tag.RowsAffected(), tbl.name, w.sql)
			}
			if w.privilege == "UPDATE" { // A's own rows are writable (deleting them would spoil later checks)
				if tag, err = tx.Exec(t.Context(), w.sql, a); err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					t.Errorf("workspace A could not update its own rows of %s", tbl.name)
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s in %s: %v", w.privilege, tbl.name, err)
		}
	}
}

// updatableColumn is a column of the table the app role may update, the key column when it may: ""
// when it may update none. A column-level grant counts, which has_table_privilege does not see.
func updatableColumn(t *testing.T, d *testutil.DB, tbl table) string {
	t.Helper()
	var col string
	err := d.App.QueryRow(t.Context(), `
		SELECT a.attname FROM pg_attribute a
		WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped
		  AND has_column_privilege($1::regclass, a.attnum, 'UPDATE')
		ORDER BY a.attname = $2 DESC, a.attnum
		LIMIT 1`, tbl.name, tbl.key).Scan(&col)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return col
}

// privileged reports whether the app role holds privilege on the table.
func privileged(t *testing.T, d *testutil.DB, tbl table, privilege string) bool {
	t.Helper()
	var ok bool
	if err := d.App.QueryRow(t.Context(), "SELECT has_table_privilege($1::regclass, $2::text)", tbl.name, privilege).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}
