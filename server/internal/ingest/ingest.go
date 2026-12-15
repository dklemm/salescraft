// Package ingest is product-led ingest (docs/SPEC.md §3.10): the ingest keys a product's backend signs
// its events with, the derivation of their signing secrets from the server's CRM_INGEST_KEY, the
// verification of a signed request (HMAC-SHA256 within a replay window), and the endpoint
// POST /ingest/v1/events, an adapter like REST: it authenticates the request as the key's integration
// actor and runs each event as its own ingest.record command (RecordCommand); it writes nothing itself
// but the key's last use.
//
// A signing secret is never stored: the database keeps a random salt per key, and the secret is
// HKDF-SHA256 of CRM_INGEST_KEY with that salt, the workspace and the key's id, so a copy of the
// database verifies and signs nothing (docs/assumptions/inbound.md#a6).
package ingest

import (
	"github.com/chaordic-io/crm/server/internal/command"
)

// The expected outcomes of ingest (docs/SPEC.md §3.10, §5.3).
var (
	// ErrSignatureInvalid: the request names no key in use here, or its signature does not match. The
	// answer never says which: an unknown key, a revoked key, a malformed header and a wrong signature
	// all get it.
	ErrSignatureInvalid = &command.Error{Kind: command.KindUnauthenticated, Code: "ingest_signature_invalid", Detail: "the request is not signed by an ingest key in use in this workspace"}
	// ErrTimestampOutOfWindow: the signature matches, but its timestamp is more than Window from now.
	ErrTimestampOutOfWindow = &command.Error{Kind: command.KindUnauthenticated, Code: "ingest_timestamp_out_of_window", Detail: "the request's timestamp is more than 5 minutes from the server's time; sign it again with the current time"}
	// ErrRateLimited: the key signed more than RequestsPerKey requests in the last minute.
	ErrRateLimited = &command.Error{Kind: command.KindRateLimited, Code: "ingest_rate_limited", Detail: "more than 600 requests a minute with this ingest key; try again shortly"}

	// ErrNotConfigured: the server has no CRM_INGEST_KEY, so no ingest key can be made or verified.
	ErrNotConfigured = &command.Error{Kind: command.KindConflict, Code: "ingest_not_configured", Detail: "product ingest is off on this server: its operator has not set CRM_INGEST_KEY"}
	// ErrKeyNotFound: no such ingest key in this workspace (or it is of a line hidden from the actor).
	ErrKeyNotFound = command.NotFound("ingest_key_not_found", "no such ingest key in this workspace")
	// ErrKeyLimit: the product has MaxLiveKeys keys in use already.
	ErrKeyLimit = &command.Error{Kind: command.KindConflict, Code: "ingest_key_limit", Detail: "a product has at most two ingest keys in use: revoke one first"}

	// ErrDuplicateEvent is what ingest.record answers for an event whose id the product sent before:
	// nothing changes, and the endpoint reports the event as a duplicate.
	ErrDuplicateEvent = &command.Error{Kind: command.KindConflict, Code: "ingest_event_duplicate", Detail: "the product sent an event with this id before"}
)
