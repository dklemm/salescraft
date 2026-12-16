package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
)

// CommandPathPrefix is where commands are exposed: POST /v1/commands/<name>.
const CommandPathPrefix = "/v1/commands/"

// MaxBodyBytes is the largest input of a command whose Info sets no MaxBody (command.Info.BodyLimit).
const MaxBodyBytes = command.DefaultMaxBody

// Request headers a command takes.
const (
	// HeaderIdempotencyKey carries the idempotency key (command.Options.IdempotencyKey).
	HeaderIdempotencyKey = "Idempotency-Key"
	// HeaderIfMatch carries the expected version of the record the command changes, as an entity tag
	// ("3") (command.Options.ExpectedVersion).
	HeaderIfMatch = "If-Match"
	// HeaderReplayed is "true" on a response stored under the idempotency key: the command did not run again.
	HeaderReplayed = "Idempotent-Replayed"
	// HeaderRationale carries an agent's reason for the command (command.Options.Rationale), UTF-8
	// percent-encoded: what a person reads on the Proposal it may become (docs/SPEC.md R-3.12.3).
	HeaderRationale = "CRM-Rationale"
)

// Proposed is the answer of a command an agent's autonomy policy turned into a Proposal: 202, the
// command has not run (docs/SPEC.md R-3.12.4).
type Proposed struct {
	Proposal command.Proposal `json:"proposal"`
}

// Runner runs commands: the command layer.
type Runner interface {
	Registry() *command.Registry
	Run(ctx context.Context, actor *command.Actor, name string, input any, opts command.Options) (command.Result, error)
}

// Authenticator returns the actor a request is made as, or an error: command.ErrUnauthenticated when
// the request carries no valid credentials.
type Authenticator func(r *http.Request) (command.Actor, error)

// Unauthenticated refuses every request: the authenticator until sign-in exists.
func Unauthenticated(*http.Request) (command.Actor, error) {
	return command.Actor{}, command.ErrUnauthenticated
}

// The security schemes of the OpenAPI document: the session cookie and a bearer token, each for
// commands and queries (docs/SPEC.md R-3.9.2, R-3.13.5); which kind of token reads or runs what, the
// bearer scheme's description says.
const (
	SecuritySession = "session"
	SecurityBearer  = "bearer"
)

// newAPI is the huma API on the router, with the OpenAPI document's metadata and none of huma's own
// routes (docs, schemas, the spec): the spec is committed as api/openapi.yaml.
func newAPI(r chi.Router) huma.API {
	cfg := huma.DefaultConfig("CRM API", "1")
	cfg.Info.Description = "Every change to the CRM is a command: POST /v1/commands/<name> with the command's " +
		"input as JSON. Errors are application/problem+json with a stable code."
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	cfg.CreateHooks = nil // no $schema links in bodies: the API's bodies are exactly the schemas below
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		SecuritySession: {
			Type: "apiKey", In: "cookie", Name: auth.Cookies{Secure: true}.SessionName(),
			Description: "The session cookie sign-in sets (" + auth.Cookies{}.SessionName() + " where workspaces are served over plain HTTP). " +
				"A command sent with it also needs the session's X-CSRF-Token header.",
		},
		SecurityBearer: {
			Type: "http", Scheme: "bearer",
			Description: "A token in Authorization: Bearer <token>, its kind by its prefix; never sign-in. " +
				"A request with an Authorization header is authenticated by it alone and needs no CSRF token.",
		},
	}
	cfg.Components.Schemas.RegisterTypeAlias(reflect.TypeFor[uuid.UUID](), reflect.TypeFor[uuidString]())
	cfg.Components.Schemas.RegisterTypeAlias(reflect.TypeFor[money.Decimal](), reflect.TypeFor[decimalString]())
	cfg.Components.Schemas.RegisterTypeAlias(reflect.TypeFor[money.Code](), reflect.TypeFor[currencyCode]())
	return humachi.New(r, cfg)
}

// decimalString is how a money.Decimal appears in the schemas: a string in plain decimal notation,
// never a JSON number (docs/SPEC.md §4.4 "Money").
type decimalString string

// Schema describes a decimal.
func (decimalString) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeString, Pattern: `^-?[0-9]+(\.[0-9]{1,18})?$`, MaxLength: ptr(40),
		Description: `An exact decimal number as a string, e.g. "8.50"`,
	}
}

// currencyCode is how a money.Code appears in the schemas: three upper-case letters (ISO 4217).
type currencyCode string

// Schema describes a currency code.
func (currencyCode) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Pattern: "^[A-Z]{3}$", Description: "An ISO 4217 alphabetic currency code, e.g. EUR"}
}

// uuidString is how a uuid.UUID appears in the schemas: a string in UUID format (huma would otherwise
// describe it as a plain string, its text form).
type uuidString string

// Schema describes a UUID.
func (uuidString) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Format: "uuid"}
}

// Spec is the OpenAPI document (YAML) of every command in the registry that REST exposes (Exposed), the
// queries and the sign-in endpoints (MountAuth).
func Spec(reg *command.Registry, queries ...Query) ([]byte, error) {
	return SpecWith(reg, queries)
}

// Describer adds the operations of an endpoint outside the command and query routes to the OpenAPI
// document (the ingest endpoint).
type Describer func(api huma.API)

// SpecWith is Spec with the operations of more endpoints: what `make gen` writes to api/openapi.yaml.
func SpecWith(reg *command.Registry, queries []Query, more ...Describer) ([]byte, error) {
	out, err := document(reg, queries, more).YAML()
	if err != nil {
		return nil, fmt.Errorf("httpapi: encode the OpenAPI document: %w", err)
	}
	return out, nil
}

// SpecJSON is Spec as JSON: the same document, for a reader in the server (the MCP tools' schemas),
// which would otherwise spend most of the server's start encoding YAML and parsing it back.
func SpecJSON(reg *command.Registry, queries ...Query) ([]byte, error) {
	out, err := document(reg, queries, nil).MarshalJSON()
	if err != nil {
		return nil, fmt.Errorf("httpapi: encode the OpenAPI document: %w", err)
	}
	return out, nil
}

// document is the OpenAPI document of reg's exposed commands, queries and more.
func document(reg *command.Registry, queries []Query, more []Describer) *huma.OpenAPI {
	api := newAPI(chi.NewRouter())
	for _, c := range reg.All() {
		if Exposed(c) {
			describe(api, c)
		}
	}
	for i := range queries {
		describeQuery(api, &queries[i])
	}
	describeAuth(api)
	for _, d := range more {
		d(api)
	}
	describeClientErrors(api)
	openResponseSchemas(api.OpenAPI())
	return api.OpenAPI()
}

// Exposed reports whether REST has a route for the command: every command but those needing the
// permission operator (crmd admin only) or ingest (the ingest endpoint only; docs/SPEC.md §2).
func Exposed(c command.Command) bool {
	p := c.Info().Permission
	return p != command.PermOperator && p != command.PermIngest
}

// Mount exposes every command of the runner's registry that REST exposes (Exposed) on the router.
func Mount(r chi.Router, run Runner, authn Authenticator, logger *slog.Logger) {
	api := newAPI(r)
	for _, c := range run.Registry().All() {
		if !Exposed(c) {
			continue
		}
		h := &commandHandler{cmd: c, run: run, auth: authn, log: logger, registry: api.OpenAPI().Components.Schemas}
		op := describe(api, c)
		h.schema = op.RequestBody.Content["application/json"].Schema
		api.Adapter().Handle(op, func(ctx huma.Context) {
			req, w := humachi.Unwrap(ctx)
			h.serve(w, req)
		})
	}
}

// commandParams are the headers a command takes: Idempotency-Key, If-Match unless the command checks
// no version (naming the record whose version it carries, command.VersionOwner), and the CSRF header.
func commandParams(c command.Command) []*huma.Param {
	params := []*huma.Param{{
		Name: HeaderIdempotencyKey, In: "header",
		Description: "Retrying with the same key and input within 24 hours returns the first result without running the command again.",
		Schema:      &huma.Schema{Type: huma.TypeString, MinLength: ptr(1), MaxLength: ptr(255)},
	}}
	record := "record"
	if owner, ok := reflect.Zero(c.InputType()).Interface().(command.VersionOwner); ok {
		record = owner.VersionOf()
	}
	if record != command.NoVersion {
		params = append(params, &huma.Param{
			Name: HeaderIfMatch, In: "header",
			Description: `The version of the ` + record + ` you read, as an entity tag ("3"); the command fails with 409 if it has changed since.`,
			Schema:      &huma.Schema{Type: huma.TypeString},
		})
	}
	if command.Proposable(c) {
		params = append(params, &huma.Param{
			Name: HeaderRationale, In: "header",
			Description: "An agent's reason for the command, UTF-8 percent-encoded, at most 2000 characters, no control character but tabs and line breaks " +
				"(else 422 invalid_rationale): " +
				"kept on the Proposal the command becomes when the agent's policy needs a person's approval, otherwise ignored.",
			Schema: &huma.Schema{Type: huma.TypeString},
		})
	}
	return append(params, csrfParam())
}

// describe adds the command's operation to the API's OpenAPI document.
func describe(api huma.API, c command.Command) *huma.Operation {
	info := c.Info()
	reg := api.OpenAPI().Components.Schemas
	problem := problemResponse(reg)
	op := &huma.Operation{
		OperationID: info.Name,
		Method:      http.MethodPost,
		Path:        CommandPathPrefix + info.Name,
		Summary:     info.Summary,
		Description: info.Description,
		Tags:        []string{info.Name[:strings.IndexByte(info.Name, '.')]},
		Extensions:  map[string]any{"x-permission": string(info.Permission)},
		Security:    []map[string][]string{{SecuritySession: {}}, {SecurityBearer: {}}},
		Parameters:  commandParams(c),
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/json": {Schema: reg.Schema(c.InputType(), true, "")},
		}},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "The command ran (or, with " + HeaderReplayed + ": true, had already run under this idempotency key).",
				Headers:     replayedHeader(),
				Content:     map[string]*huma.MediaType{"application/json": {Schema: reg.Schema(c.OutputType(), true, "")}},
			},
			"400": problem("The request is malformed (not JSON, an unreadable body, a bad If-Match header)."),
			"401": problem("No valid credentials: no session cookie, or an Authorization: Bearer token that is malformed, unknown in this workspace, revoked or expired, or of a deactivated agent (unauthenticated)."),
			"403": problem("The actor may not run this command (forbidden, business_line_forbidden), a request with the session cookie lacks the session's X-CSRF-Token header (csrf_token_invalid), " +
				"or, for an agent's token: the agent's policy denies the command (agent_policy_denied) or needs a person's approval for one " +
				"that keeps its input off the event log and so cannot wait as a proposal (approval_required), " +
				"or the token lacks crm:write (insufficient_scope)."),
			"404": problem("The host names no workspace (workspace_not_found), or a record the input names does not exist."),
			"409": problem("A conflict: the record changed since it was read (version_conflict), the idempotency key was used for another request (idempotency_key_reused), or a command's own code (e.g. last_owner, business_line_name_taken)."),
			"413": problem("The input is larger than " + sizeText(info.BodyLimit()) + " (body_too_large)."),
			"415": problem("The body is not sent as application/json."),
			"422": {Description: invalidDescription(c), Content: map[string]*huma.MediaType{
				ProblemContentType: {Schema: reg.Schema(reflect.TypeFor[ValidationProblem](), true, "")},
			}},
			"429": tooManyRequests(problem),
			"500": problem("The server failed."),
		},
	}
	switch {
	case c.InputType().Implements(reflect.TypeFor[command.OutreachScoped]()):
		op.Responses["403"] = outreachResponse(reg, op.Responses["403"].Description+
			" An outreach command the outreach rules deny is 403 outreach_denied, its detail the rule's reason (e.g. denied: cold email to DE (rule DACH-cold-email)) "+
			"and its body naming the rule, every denying rule, the channel, the country and the person or organisation, "+
			"and whether a person may override it with outreachOverride (overridable); an agent never may (docs/SPEC.md R-3.14.4). "+
			"Those fields are present only when the code is outreach_denied.")
	case command.Delegates(c):
		op.Responses["403"] = outreachResponse(reg, op.Responses["403"].Description+
			" When the command it runs in its place is an outreach command the outreach rules now deny, it is 403 outreach_denied, "+
			"its body naming the rule, every denying rule, the channel, the country and the person or organisation (docs/SPEC.md R-3.14.7): "+
			"nothing runs and the Proposal stays pending. An approval carries no override; overridable says whether a person may "+
			"run the command themselves with outreachOverride. Those fields are present only when the code is outreach_denied.")
	}
	if command.Proposable(c) {
		op.Responses["202"] = &huma.Response{
			Description: "For an agent whose autonomy policy needs a person's approval for this command: the command has not run; " +
				"it is now a pending Proposal (with " + HeaderReplayed + ": true, one made already under this idempotency key).",
			Headers: replayedHeader(),
			Content: map[string]*huma.MediaType{"application/json": {Schema: reg.Schema(reflect.TypeFor[Proposed](), true, "")}},
		}
	}
	api.OpenAPI().AddOperation(op)
	return op
}

// replayedHeader is the Idempotent-Replayed header of a command's 200 and 202 responses.
func replayedHeader() map[string]*huma.Param {
	return map[string]*huma.Param{HeaderReplayed: {
		Description: "true when the result was stored under the idempotency key and the command did not run again",
		Schema:      &huma.Schema{Type: huma.TypeString, Enum: []any{"true"}},
	}}
}

// invalidDescription is the 422 of a command: invalid_rationale only for a data command, the only
// kind that takes the CRM-Rationale header (a Proposal is made only of one, R-3.12.3).
func invalidDescription(c command.Command) string {
	if command.Proposable(c) {
		return "The input, the Idempotency-Key or the CRM-Rationale is invalid (invalid_input with every reason, invalid_idempotency_key, invalid_rationale, or a command's own code)."
	}
	return "The input or the Idempotency-Key is invalid (invalid_input with every reason, invalid_idempotency_key, or a command's own code)."
}

// tooManyRequests is the 429 of a command: a bearer token over its rate (R-3.9.2), with Retry-After.
func tooManyRequests(problem func(string) *huma.Response) *huma.Response {
	r := problem("More requests with this bearer token than its rate allows (too_many_attempts; each kind's rate is in the bearer security scheme); retry after the seconds Retry-After gives.")
	r.Headers = map[string]*huma.Param{
		"Retry-After": {Description: "Seconds to wait before retrying.", Schema: &huma.Schema{Type: huma.TypeInteger, Minimum: new(1.0)}},
	}
	return r
}

func ptr[T any](v T) *T { return &v }

// commandHandler serves one command.
type commandHandler struct {
	cmd      command.Command
	run      Runner
	auth     Authenticator
	log      *slog.Logger
	registry huma.Registry
	schema   *huma.Schema
}

func (h *commandHandler) serve(w http.ResponseWriter, r *http.Request) {
	actor, err := h.auth(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	opts, err := options(r, h.cmd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	info := h.cmd.Info()
	in, err := decodeInput(w, r, h.registry, h.schema, h.cmd.InputType(), info.BodyLimit())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.run.Run(r.Context(), &actor, h.cmd.Info().Name, in, opts)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status, out := http.StatusOK, res.Output
	if res.Proposed {
		// The agent's policy made it a Proposal: accepted, not run (R-3.12.4).
		proposal, ok := res.Output.(command.Proposal)
		if !ok {
			h.fail(w, r, fmt.Errorf("a proposal's output is %T", res.Output))
			return
		}
		status, out = http.StatusAccepted, Proposed{Proposal: proposal}
	}
	body, err := json.Marshal(out)
	if err != nil {
		h.fail(w, r, fmt.Errorf("encode the output: %w", err))
		return
	}
	if res.Replayed {
		w.Header().Set(HeaderReplayed, "true")
	}
	writeBody(w, status, body)
}

// writeJSON answers v, a value of a schema type whose encoding cannot fail, as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, _ := json.Marshal(v) //nolint:errchkjson // the API's own output types: strings, numbers, uuids, times and slices of them
	writeBody(w, status, body)
}

// writeBody answers an encoded JSON body.
func writeBody(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write(append(body, '\n'))
}

// badRequest is a request the adapter cannot read.
type badRequestError struct {
	status int
	code   string
	detail string
}

func (e *badRequestError) Error() string { return e.code + ": " + e.detail }

// invalidInput is input that fails its schema: a command's body, or a query's parameters (detail
// says which; empty for a command).
type invalidInputError struct {
	errs   []FieldError
	detail string
}

func (e *invalidInputError) Error() string {
	return fmt.Sprintf("invalid input: %d errors", len(e.errs))
}

// options reads the command options from the request headers. An Idempotency-Key header sent empty or
// more than once is an invalid key, not a missing one: the client meant to send a key. Only a data
// command an agent may propose reads CRM-Rationale (commandParams): another ignores it, as its contract names no such header.
func options(r *http.Request, c command.Command) (command.Options, error) {
	var opts command.Options
	if keys, sent := r.Header[http.CanonicalHeaderKey(HeaderIdempotencyKey)]; sent {
		if len(keys) != 1 || keys[0] == "" {
			return opts, command.ErrInvalidIdempotencyKey
		}
		opts.IdempotencyKey = keys[0]
	}
	if v := r.Header.Get(HeaderIfMatch); v != "" {
		version, ok := ParseVersionTag(v)
		if !ok {
			return opts, &badRequestError{http.StatusBadRequest, "invalid_if_match", `If-Match must be a record version as an entity tag, e.g. "3"`}
		}
		opts.ExpectedVersion = &version
	}
	if v := r.Header.Get(HeaderRationale); v != "" && command.Proposable(c) {
		rationale, err := url.PathUnescape(v)
		if err != nil {
			return opts, command.ErrInvalidRationale.WithDetail(HeaderRationale + " is UTF-8 text, percent-encoded, of at most 2000 characters")
		}
		opts.Rationale = rationale
	}
	return opts, nil
}

// ParseVersionTag reads a record version from an If-Match value: a strong entity tag holding a
// non-negative integer ("3"), or the bare integer.
func ParseVersionTag(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	if v == "" || v[0] < '0' || v[0] > '9' {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// JSONContentType reports whether a Content-Type names JSON: application/json or an application/*+json type.
func JSONContentType(v string) bool {
	mt, _, err := mime.ParseMediaType(v)
	if err != nil {
		return false
	}
	return mt == "application/json" || (strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json"))
}

// decodeInput reads the body, validates it against the input schema and decodes it into a new value
// of typ (returned as a pointer). A request that does not declare its body as JSON is refused before
// it is read: a browser sends text/plain and form bodies across origins without asking first, and
// those must never run a command.
func decodeInput(w http.ResponseWriter, r *http.Request, registry huma.Registry, schema *huma.Schema, typ reflect.Type, limit int64) (any, error) {
	if !JSONContentType(r.Header.Get("Content-Type")) {
		return nil, &badRequestError{http.StatusUnsupportedMediaType, "unsupported_media_type", "send the input as application/json"}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			return nil, &badRequestError{http.StatusRequestEntityTooLarge, "body_too_large", "the input is larger than " + sizeText(limit)}
		}
		return nil, &badRequestError{http.StatusBadRequest, "unreadable_body", "the request body could not be read"}
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &badRequestError{http.StatusBadRequest, "malformed_json", "the body is not valid JSON"}
	}
	res := &huma.ValidateResult{}
	huma.Validate(registry, schema, huma.NewPathBuffer([]byte("body"), len("body")), huma.ModeWriteToServer, parsed, res)
	if len(res.Errors) > 0 {
		errs := make([]FieldError, 0, len(res.Errors))
		for _, e := range res.Errors {
			fe := FieldError{Message: e.Error()}
			if d, ok := errors.AsType[*huma.ErrorDetail](e); ok {
				fe = FieldError{Location: d.Location, Message: d.Message}
			}
			errs = append(errs, fe)
		}
		return nil, &invalidInputError{errs: errs}
	}
	in := reflect.New(typ)
	if err := json.Unmarshal(body, in.Interface()); err != nil {
		// The schema admitted it, so this is a value the type cannot hold (e.g. a malformed uuid).
		return nil, &invalidInputError{errs: []FieldError{{Location: "body", Message: err.Error()}}}
	}
	return in.Interface(), nil
}

// sizeText is a body limit as a person reads it: whole MiB ("1 MiB"), else bytes.
func sizeText(n int64) string {
	const mib = 1 << 20
	if n%mib == 0 {
		return strconv.FormatInt(n/mib, 10) + " MiB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// statusOf is the HTTP status of an expected outcome.
func statusOf(k command.Kind) int {
	switch k {
	case command.KindInvalid:
		return http.StatusUnprocessableEntity
	case command.KindUnauthenticated:
		return http.StatusUnauthorized
	case command.KindForbidden:
		return http.StatusForbidden
	case command.KindNotFound:
		return http.StatusNotFound
	case command.KindConflict:
		return http.StatusConflict
	case command.KindRateLimited:
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}

// fail answers an error: expected outcomes as their problem, quietly; anything else as 500, logged once
// at error level (CLAUDE.md "Observable, with quiet logs").
func (h *commandHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, h.log, "command failed", err, "command", h.cmd.Info().Name)
}

// inputRefusal is where an adapter reports a refusal by the input's own rules (command.CodeInvalidInput
// from Validate or a reader): the location of its one error and the problem's detail.
type inputRefusal struct{ location, detail string }

var (
	// commandInputRefusal: a command's input is its JSON body.
	commandInputRefusal = inputRefusal{"body", "the input breaks the command's rules"}
	// queryInputRefusal: a query's input is its path and query parameters; it has no body (docs/SPEC.md §5.3).
	queryInputRefusal = inputRefusal{"query", "the path or query parameters break the query's rules"}
)

// writeError answers err: an expected outcome (*command.Error, a request the adapter cannot read, an
// input that fails its schema) as its problem, quietly; a request its client abandoned with 499 and a
// debug record; anything else as 500, logged once at error level as msg with the attributes given. A
// refusal by the input's own rules is reported at the body.
func writeError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, msg string, err error, attrs ...any) {
	writeErrorFor(w, r, commandInputRefusal, logger, msg, err, attrs...)
}

// WriteError answers err as writeError does, for an adapter outside this package (the ingest
// endpoint): an expected outcome as its problem, quietly; anything else as 500, logged once at error
// level as msg.
func WriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, msg string, err error, attrs ...any) {
	writeError(w, r, logger, msg, err, attrs...)
}

// writeErrorFor is writeError with the place a refusal by the input's own rules is reported at.
func writeErrorFor(w http.ResponseWriter, r *http.Request, at inputRefusal, logger *slog.Logger, msg string, err error, attrs ...any) {
	if secs, ok := retryAfterSeconds(err); ok {
		w.Header().Set("Retry-After", secs)
	}
	if e, ok := errors.AsType[*command.Error](err); ok {
		status := statusOf(e.Kind)
		if e.Kind == command.KindInvalid && e.Code == command.CodeInvalidInput {
			// The input's own rules refused it (Validate, or a reader's check): the same shape as a
			// schema refusal, with the reason as the one error.
			p := newProblem(r, status, e.Code, at.detail)
			writeProblem(w, status, ValidationProblem{Problem: p, Errors: []FieldError{{Location: at.location, Message: e.Detail}}})
			return
		}
		if e.Outreach != nil {
			writeProblem(w, status, OutreachProblem{Problem: newProblem(r, status, e.Code, e.Detail), OutreachDenied: *e.Outreach})
			return
		}
		if status != http.StatusInternalServerError {
			WriteProblem(w, r, status, e.Code, e.Detail)
			return
		}
	}
	if e, ok := errors.AsType[*badRequestError](err); ok {
		WriteProblem(w, r, e.status, e.code, e.detail)
		return
	}
	if e, ok := errors.AsType[*invalidInputError](err); ok {
		detail := e.detail
		if detail == "" {
			detail = "the input does not match the command's schema"
		}
		p := newProblem(r, http.StatusUnprocessableEntity, command.CodeInvalidInput, detail)
		writeProblem(w, http.StatusUnprocessableEntity, ValidationProblem{Problem: p, Errors: e.errs})
		return
	}
	if e, ok := errors.AsType[Unavailable](err); ok && !clientGone(r, err) {
		// A failure of the server, logged as one, that the client may retry: its own code, not internal.
		logger.ErrorContext(r.Context(), msg, append(attrs, "error", err.Error())...)
		WriteProblem(w, r, http.StatusServiceUnavailable, e.Unavailable(), "")
		return
	}
	if clientGone(r, err) {
		// An expected outcome, not a failure: the client stopped waiting (a page left, a fetch aborted)
		// and the work was cancelled with its request. Nobody reads the answer; the status is for the
		// request's trace, metrics and access log.
		logger.DebugContext(r.Context(), "request abandoned by the client", append(attrs, "error", err.Error())...)
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	logger.ErrorContext(r.Context(), msg, append(attrs, "error", err.Error())...)
	WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
}

// Unavailable is a failure of the server that the client may retry later, with the code it is answered
// with (report.ErrTimeout: report_timeout): 503 with that code, logged once at error level like any
// failure, rather than 500 internal. A query that can fail so says when (QueryInfo.Unavailable).
type Unavailable interface {
	error
	Unavailable() string
}

// StatusClientClosedRequest is the status recorded for a request its client abandoned before the
// answer (nginx's 499; HTTP has none): an expected outcome, not a failure of the server.
const StatusClientClosedRequest = 499

// clientGone reports whether err is the request's own cancellation: the client closed the connection
// (or abandoned the HTTP/2 stream), so the request's context was cancelled and the work with it. A
// cancellation while the request is still wanted, or a deadline, is a real failure.
func clientGone(r *http.Request, err error) bool {
	return errors.Is(err, context.Canceled) && errors.Is(r.Context().Err(), context.Canceled)
}
