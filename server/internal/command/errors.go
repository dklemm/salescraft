package command

// Kind classifies an expected outcome of a command: the client's to fix, never a failure of the
// server, so never logged at error level. Adapters map it to their status (HTTP: 422, 401, 403, 404,
// 409, 429).
type Kind uint8

// The kinds of expected outcome.
const (
	KindInvalid Kind = iota + 1
	KindUnauthenticated
	KindForbidden
	KindNotFound
	KindConflict
	// KindRateLimited: too many attempts in a short time; the caller may try again later.
	KindRateLimited
)

// Error is an expected outcome with a stable, machine-readable code (docs/SPEC.md §5.3). Two Errors
// match under errors.Is when their kind and code match, whatever their detail.
type Error struct {
	Kind Kind
	// Code is stable: clients and agents branch on it. Lower snake case.
	Code string
	// Detail explains this occurrence to a person; it never carries secrets or another workspace's data.
	Detail string
	// Outreach is set on an outreach_denied refusal only (OutreachRefusal): the outreach the rules
	// denied, which adapters answer as fields of their error (the REST problem body, the MCP error).
	Outreach *OutreachDenied
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Is matches another *Error of the same kind and code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Code == e.Code
}

// WithDetail returns a copy of e explaining this occurrence.
func (e *Error) WithDetail(detail string) *Error {
	c := *e
	c.Detail = detail
	return &c
}

// CodeInvalidInput is the code of input the command's rules refuse: a Validator's plain error, and
// adapters' schema refusals. Adapters list the reasons with it (docs/SPEC.md §5.3).
const CodeInvalidInput = "invalid_input"

// Invalid is a validation failure of the command's input.
func Invalid(code, detail string) *Error {
	return &Error{Kind: KindInvalid, Code: code, Detail: detail}
}

// NotFound is a record the command names that does not exist (or is not visible to the actor).
func NotFound(code, detail string) *Error {
	return &Error{Kind: KindNotFound, Code: code, Detail: detail}
}

// The errors of the command layer itself.
var (
	// ErrConflict: the record changed since the caller read it (optimistic concurrency).
	ErrConflict = &Error{Kind: KindConflict, Code: "version_conflict", Detail: "the record was changed by someone else; read it again and retry"}
	// ErrIdempotencyKeyReused: the idempotency key was used for another command or another input.
	ErrIdempotencyKeyReused = &Error{Kind: KindConflict, Code: "idempotency_key_reused", Detail: "this idempotency key was used for a different request"}
	// ErrForbidden: the actor's role does not grant the command's permission.
	ErrForbidden = &Error{Kind: KindForbidden, Code: "forbidden", Detail: "your role does not allow this command"}
	// ErrLineForbidden: the input names a business line the actor has no access to.
	ErrLineForbidden = &Error{Kind: KindForbidden, Code: "business_line_forbidden", Detail: "you have no access to this business line"}
	// ErrUnknownCommand: no command has this name.
	ErrUnknownCommand = &Error{Kind: KindNotFound, Code: "unknown_command", Detail: "no such command"}
	// ErrUnauthenticated: the request carries no valid credentials (raised by adapters).
	ErrUnauthenticated = &Error{Kind: KindUnauthenticated, Code: "unauthenticated", Detail: "sign in or send a valid token"}
	// ErrInvalidIdempotencyKey: the key is empty, too long or not printable ASCII.
	ErrInvalidIdempotencyKey = &Error{Kind: KindInvalid, Code: "invalid_idempotency_key", Detail: "an idempotency key is 1 to 255 printable ASCII characters"}
)
