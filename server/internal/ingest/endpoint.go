package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Path is the ingest endpoint, on the workspace's host, outside /v1 so it is versioned on its own.
const Path = "/ingest/v1/events"

// RequestsPerKey is how many requests one key may sign within a minute.
var RequestsPerKey = auth.Limit{Max: 600, Window: time.Minute}

// touchInterval is how often a key's last use is written at most.
const touchInterval = 5 * time.Minute

// The statuses of an event in the answer.
const (
	StatusCreated   = "created"
	StatusDuplicate = "duplicate"
	StatusInvalid   = "invalid"
)

// EventResults is the answer of POST /ingest/v1/events: one result per event, in the order sent.
type EventResults struct {
	Results []EventResult `json:"results" nullable:"false"`
}

// EventResult is what became of one event.
type EventResult struct {
	ID       string        `json:"id" doc:"The event's id as sent (empty when it sent none that is a string)"`
	Status   string        `json:"status" enum:"created,duplicate,invalid" doc:"created: recorded; duplicate: an event with this id was recorded before, nothing changed; invalid: not recorded, see problem"`
	LeadID   *uuid.UUID    `json:"leadId,omitempty" doc:"The lead the event went to (created only)"`
	PersonID *uuid.UUID    `json:"personId,omitempty" doc:"The person the event is about (created only)"`
	Problem  *EventProblem `json:"problem,omitempty" doc:"Why the event was not recorded (invalid only)"`
}

// EndpointConfig is what the endpoint needs.
type EndpointConfig struct {
	// Store reads the keys and records their last use.
	Store *store.Store
	// Runner runs ingest.record for each event: the command layer.
	Runner httpapi.Runner
	// Secrets derives the keys' secrets; nil (no CRM_INGEST_KEY) leaves ingest off.
	Secrets *Secrets
	Logger  *slog.Logger
	// TracerProvider and MeterProvider are telemetry's; nil is none.
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	// Now is the clock the replay window and the rate limit read; nil is time.Now.
	Now func() time.Time
	// Limit is how many requests one key may sign in a window; zero is RequestsPerKey.
	Limit auth.Limit
}

// Endpoint serves POST /ingest/v1/events.
type Endpoint struct {
	cfg      EndpointConfig
	now      func() time.Time
	limiter  *auth.Limiter
	tracer   trace.Tracer
	events   metric.Int64Counter
	rejected metric.Int64Counter
}

// NewEndpoint builds the endpoint. Ingest is off, every request answered 503 ingest_unavailable, when
// the server has no CRM_INGEST_KEY (Secrets nil), no store, or no ingest.record command.
func NewEndpoint(cfg *EndpointConfig) *Endpoint {
	e := &Endpoint{cfg: *cfg, now: cfg.Now}
	if e.now == nil {
		e.now = time.Now
	}
	tp, mp := cfg.TracerProvider, cfg.MeterProvider
	if tp == nil {
		tp = tracenoop.NewTracerProvider()
	}
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	e.tracer = tp.Tracer("github.com/chaordic-io/crm/server/internal/ingest")
	meter := mp.Meter("github.com/chaordic-io/crm/server/internal/ingest")
	// The instruments' names are constants: creating them cannot fail, and a no-op one is kept if it did.
	e.events, _ = meter.Int64Counter("crm_ingest_events_total", metric.WithDescription("Product events received, by result (created, duplicate, invalid)"))
	e.rejected, _ = meter.Int64Counter("crm_ingest_rejected_total", metric.WithDescription("Ingest requests refused before their events were read, by reason"))
	limit := cfg.Limit
	if limit.Max == 0 {
		limit = RequestsPerKey
	}
	e.limiter = auth.NewLimiter(limit, e.now)
	return e
}

// available reports whether the endpoint can record events.
func (e *Endpoint) available() bool {
	if e.cfg.Secrets == nil || e.cfg.Store == nil || e.cfg.Runner == nil {
		return false
	}
	_, ok := e.cfg.Runner.Registry().Lookup(RecordCommand)
	return ok
}

// Mount serves the endpoint on the router, which must resolve the request's workspace first
// (httpapi.ResolveWorkspace).
func (e *Endpoint) Mount(r chi.Router) {
	r.Post(Path, e.ServeHTTP)
}

// ServeHTTP checks the request before reading any event: the body within MaxBodyBytes, the key in use
// in this workspace, a matching signature, the timestamp within Window, the key's rate; then records
// each event as its own ingest.record and answers what became of each.
func (e *Endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, span := e.tracer.Start(r.Context(), "ingest.batch")
	defer span.End()
	r = r.WithContext(ctx)

	if !e.available() {
		e.reject(ctx, "unavailable")
		httpapi.WriteProblem(w, r, http.StatusServiceUnavailable, "ingest_unavailable", "product ingest is not available on this server: it is not configured or does not record product events yet")
		return
	}
	key, body, ok := e.authenticate(w, r, span)
	if !ok {
		return
	}
	raws, err := DecodeBatch(body)
	if errors.Is(err, errMalformedBody) {
		e.reject(ctx, "malformed")
		httpapi.WriteProblem(w, r, http.StatusBadRequest, "malformed_json", "the body is not a JSON object")
		return
	}
	if err != nil {
		e.reject(ctx, "invalid_batch")
		e.fail(w, r, err)
		return
	}
	span.SetAttributes(attribute.Int("ingest.events", len(raws)))
	results := make([]EventResult, len(raws))
	for i, raw := range raws {
		res, recErr := e.record(ctx, key, raw)
		if recErr != nil {
			e.fail(w, r, recErr)
			return
		}
		results[i] = res
		e.events.Add(ctx, 1, metric.WithAttributes(attribute.String("result", res.Status)))
	}
	out, err := json.Marshal(EventResults{Results: results})
	if err != nil {
		e.fail(w, r, fmt.Errorf("encode the results: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write(append(out, '\n'))
}

// signer is the key that signed a request: the integration actor it runs ingest.record as, and its
// product.
type signer struct {
	actor   *command.Actor
	product uuid.UUID
	line    uuid.UUID
}

// authenticate reads the body and checks the request's key, signature, timestamp and rate; it answers
// a refusal itself (ok false).
func (e *Endpoint) authenticate(w http.ResponseWriter, r *http.Request, span trace.Span) (*signer, []byte, bool) {
	ctx := r.Context()
	ws, ok := httpapi.WorkspaceFrom(ctx)
	if !ok {
		e.reject(ctx, "signature")
		e.fail(w, r, ErrSignatureInvalid)
		return nil, nil, false
	}
	if !httpapi.JSONContentType(r.Header.Get("Content-Type")) {
		e.reject(ctx, "media_type")
		httpapi.WriteProblem(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "send the events as application/json")
		return nil, nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			e.reject(ctx, "too_large")
			httpapi.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "the body is larger than 1 MiB")
			return nil, nil, false
		}
		e.reject(ctx, "unreadable")
		httpapi.WriteProblem(w, r, http.StatusBadRequest, "unreadable_body", "the request body could not be read")
		return nil, nil, false
	}
	keyID, err := uuid.Parse(r.Header.Get(HeaderKeyID))
	if err != nil {
		e.reject(ctx, "signature")
		e.fail(w, r, ErrSignatureInvalid)
		return nil, nil, false
	}
	span.SetAttributes(attribute.String("ingest.key_id", keyID.String()))
	key, found, err := e.key(ctx, ws, keyID)
	if err != nil {
		e.fail(w, r, err)
		return nil, nil, false
	}
	if !found || key.RevokedAt != nil {
		e.reject(ctx, "signature")
		e.fail(w, r, ErrSignatureInvalid)
		return nil, nil, false
	}
	secret, err := e.cfg.Secrets.Secret(ws, key.ID, key.Salt)
	if err != nil {
		e.fail(w, r, err)
		return nil, nil, false
	}
	if err := Verify(secret, r.Header.Get(HeaderTimestamp), strings.Join(r.Header.Values(HeaderSignature), ","), body, e.now()); err != nil {
		reason := "signature"
		if errors.Is(err, ErrTimestampOutOfWindow) {
			reason = "timestamp"
		}
		e.reject(ctx, reason)
		e.fail(w, r, err)
		return nil, nil, false
	}
	if !e.limiter.Allow(ws.String() + "/" + key.ID.String()) {
		e.reject(ctx, "rate_limited")
		w.Header().Set("Retry-After", "60")
		e.fail(w, r, ErrRateLimited)
		return nil, nil, false
	}
	if err := e.touch(ctx, ws, &key); err != nil {
		e.fail(w, r, err)
		return nil, nil, false
	}
	actor := &command.Actor{
		Kind: command.ActorIntegration, ID: key.ID, Workspace: ws,
		Lines: command.OnlyLines(key.BusinessLineID), Scope: []string{RecordCommand},
	}
	return &signer{actor: actor, product: key.ProductID, line: key.BusinessLineID}, body, true
}

// key reads the key a request names, in the request's workspace: found false when it has none.
func (e *Endpoint) key(ctx context.Context, ws, id uuid.UUID) (db.GetIngestKeyForRequestRow, bool, error) {
	var (
		row   db.GetIngestKeyForRequestRow
		found bool
	)
	err := e.cfg.Store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		row, err = q.GetIngestKeyForRequest(ctx, db.GetIngestKeyForRequestParams{WorkspaceID: ws, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return row, false, fmt.Errorf("ingest: read the key: %w", err)
	}
	return row, found, nil
}

// touch records the key's use now, at most once per touchInterval.
func (e *Endpoint) touch(ctx context.Context, ws uuid.UUID, key *db.GetIngestKeyForRequestRow) error {
	now := e.now()
	if key.LastUsedAt != nil && now.Sub(*key.LastUsedAt) < touchInterval {
		return nil
	}
	err := e.cfg.Store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		return q.TouchIngestKey(ctx, db.TouchIngestKeyParams{WorkspaceID: ws, ID: key.ID, Now: now, StaleBefore: now.Add(-touchInterval)})
	})
	if err != nil {
		return fmt.Errorf("ingest: record the key's use: %w", err)
	}
	return nil
}

// record decodes one event and runs it as ingest.record. An event the command refuses is invalid with
// the refusal; only a failure of the server is an error, which fails the request (the events before
// it stay recorded, and a retry of the batch finds them duplicates).
func (e *Endpoint) record(ctx context.Context, key *signer, raw json.RawMessage) (EventResult, error) {
	ev, err := DecodeEvent(raw)
	if err != nil {
		return invalid(EventID(raw), err), nil
	}
	in := RecordInput{ProductID: key.product, BusinessLineID: key.line, Event: ev}
	res, err := e.cfg.Runner.Run(ctx, key.actor, RecordCommand, in, command.Options{})
	switch {
	case errors.Is(err, ErrDuplicateEvent):
		return EventResult{ID: ev.ID, Status: StatusDuplicate}, nil
	case err != nil:
		if expected, ok := errors.AsType[*command.Error](err); ok {
			return invalid(ev.ID, expected), nil
		}
		return EventResult{}, fmt.Errorf("ingest: %s: %w", RecordCommand, err)
	}
	out, ok := res.Output.(RecordOutput)
	if !ok {
		return EventResult{}, fmt.Errorf("ingest: %s answered a %T", RecordCommand, res.Output)
	}
	return EventResult{ID: ev.ID, Status: StatusCreated, LeadID: &out.LeadID, PersonID: &out.PersonID}, nil
}

// invalid is the result of an event that was not recorded.
func invalid(id string, err error) EventResult {
	p := &EventProblem{Code: command.CodeInvalidInput, Detail: err.Error()}
	if expected, ok := errors.AsType[*command.Error](err); ok {
		p = &EventProblem{Code: expected.Code, Detail: expected.Detail}
	}
	return EventResult{ID: id, Status: StatusInvalid, Problem: p}
}

func (e *Endpoint) reject(ctx context.Context, reason string) {
	e.rejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

func (e *Endpoint) fail(w http.ResponseWriter, r *http.Request, err error) {
	httpapi.WriteError(w, r, e.cfg.Logger, "ingest request failed", err)
}

// Describe adds the endpoint's operation to the OpenAPI document (httpapi.SpecWith).
func Describe(api huma.API) {
	reg := api.OpenAPI().Components.Schemas
	problem := httpapi.ProblemResponse(reg)
	header := func(name, desc string, s *huma.Schema) *huma.Param {
		return &huma.Param{Name: name, In: "header", Required: true, Description: desc, Schema: s}
	}
	rateLimited := problem("More than 600 requests in a minute with this key (ingest_rate_limited); retry after the seconds Retry-After gives.")
	rateLimited.Headers = map[string]*huma.Param{
		"Retry-After": {Description: "Seconds to wait before retrying: 60.", Schema: &huma.Schema{Type: huma.TypeInteger, Minimum: new(0.0)}},
	}
	api.OpenAPI().AddOperation(&huma.Operation{
		OperationID: "ingest.events", Method: http.MethodPost, Path: Path, Tags: []string{"ingest"},
		Summary: "Send a product's events",
		Description: "Sent by the product's backend, signed with one of the product's ingest keys: " +
			"X-CRM-Signature is v1=hex(HMAC-SHA256(secret, X-CRM-Timestamp + \".\" + raw body)), the timestamp within 5 minutes of the server's time. " +
			"Each event is recorded on its own (as the command ingest.record), so one invalid event does not fail the others; an event whose id was sent before is a duplicate and changes nothing. " +
			"At most 600 requests a minute per key.",
		Parameters: []*huma.Param{
			header(HeaderKeyID, "The id of the ingest key that signed the request.", &huma.Schema{Type: huma.TypeString, Format: "uuid"}),
			header(HeaderTimestamp, "When the request was signed, in Unix seconds.", &huma.Schema{Type: huma.TypeString, Pattern: "^[0-9]{1,12}$"}),
			header(HeaderSignature, "v1=<64 hex digits>; several, separated by commas, are allowed.", &huma.Schema{Type: huma.TypeString}),
		},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(reflect.TypeFor[EventBatch](), true, "")},
		}},
		Responses: map[string]*huma.Response{
			"200": {Description: "What became of each event, in the order sent.", Content: map[string]*huma.MediaType{
				"application/json": {Schema: reg.Schema(reflect.TypeFor[EventResults](), true, "")},
			}},
			"400": problem("The body is not a JSON object (malformed_json) or could not be read (unreadable_body)."),
			"401": problem("The request is not signed by an ingest key in use in this workspace (ingest_signature_invalid: also for an unknown or revoked key), or its timestamp is more than 5 minutes from the server's time (ingest_timestamp_out_of_window)."),
			"404": problem("The host names no workspace (workspace_not_found)."),
			"413": problem("The body is larger than 1 MiB (body_too_large)."),
			"415": problem("The body is not sent as application/json (unsupported_media_type)."),
			"422": httpapi.ValidationResponse(reg, "The body is not {\"events\": [...]} with 1 to 100 events (invalid_input)."),
			"429": rateLimited,
			"500": problem("The server failed."),
			"503": problem("Product ingest is not available on this server (ingest_unavailable): its operator has not set CRM_INGEST_KEY, or this server does not record product events yet."),
		},
	})
}
