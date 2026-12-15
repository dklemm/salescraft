package ingest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// The request headers of a signed ingest request (docs/SPEC.md §3.10).
const (
	// HeaderKeyID names the ingest key that signed the request (its id, a UUID).
	HeaderKeyID = "X-CRM-Key-Id"
	// HeaderTimestamp is when the request was signed, in Unix seconds.
	HeaderTimestamp = "X-CRM-Timestamp"
	// HeaderSignature holds the signatures: `v1=<hex>`, several separated by commas.
	HeaderSignature = "X-CRM-Signature"
)

// Window is how far a request's timestamp may be from the server's time, either way: a signed request
// replayed later than this is refused.
const Window = 300 * time.Second

// SignatureScheme names the one signature scheme: HMAC-SHA256 of `<timestamp>.<body>` under the
// key's secret, in lower-case hex.
const SignatureScheme = "v1"

// MaxSignatures is the most entries a signature header may hold.
const MaxSignatures = 8

// maxTimestampDigits bounds the timestamp header (Unix seconds are 10 digits until the year 2286).
const maxTimestampDigits = 12

// Sign is the v1 signature of a request: hex(HMAC-SHA256(secret, timestamp + "." + body)), where
// timestamp is the X-CRM-Timestamp header exactly as sent and body the raw request body.
func Sign(secret, timestamp string, body []byte) string {
	return hex.EncodeToString(mac(secret, timestamp, body))
}

// SignatureHeader is the X-CRM-Signature value of one v1 signature.
func SignatureHeader(secret, timestamp string, body []byte) string {
	return SignatureScheme + "=" + Sign(secret, timestamp, body)
}

func mac(secret, timestamp string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte{'.'})
	m.Write(body)
	return m.Sum(nil)
}

// ParseSignatures reads an X-CRM-Signature value: entries `<scheme>=<value>` separated by commas,
// with optional spaces around them. It returns the v1 signatures (32 bytes each), ignoring entries of
// other schemes (later versions); ok is false for a value with no v1 signature, a malformed entry, a
// v1 value that is not 64 hex digits, or more than MaxSignatures entries.
func ParseSignatures(header string) (sigs [][]byte, ok bool) {
	entries := strings.Split(header, ",")
	if len(entries) > MaxSignatures {
		return nil, false
	}
	for _, e := range entries {
		scheme, value, found := strings.Cut(strings.TrimSpace(e), "=")
		if !found || scheme == "" {
			return nil, false
		}
		if scheme != SignatureScheme {
			continue
		}
		if len(value) != 2*sha256.Size {
			return nil, false
		}
		sig, err := hex.DecodeString(value)
		if err != nil {
			return nil, false
		}
		sigs = append(sigs, sig)
	}
	return sigs, len(sigs) > 0
}

// ParseTimestamp reads an X-CRM-Timestamp value: Unix seconds, 1 to 12 decimal digits.
func ParseTimestamp(header string) (time.Time, bool) {
	if header == "" || len(header) > maxTimestampDigits {
		return time.Time{}, false
	}
	for _, c := range header {
		if c < '0' || c > '9' {
			return time.Time{}, false
		}
	}
	secs, err := strconv.ParseInt(header, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(secs, 0), true
}

// Verify checks a request signed with secret: one of the signature header's v1 signatures matches
// (compared in constant time), else ErrSignatureInvalid, also for a malformed header; then the
// timestamp is within Window of now, else ErrTimestampOutOfWindow. The signature is checked first, so
// the window is reported only to a caller who holds the secret.
func Verify(secret, timestampHeader, signatureHeader string, body []byte, now time.Time) error {
	at, okTime := ParseTimestamp(timestampHeader)
	sigs, okSigs := ParseSignatures(signatureHeader)
	if !okTime || !okSigs {
		return ErrSignatureInvalid
	}
	want := mac(secret, timestampHeader, body)
	matched := false
	for _, sig := range sigs {
		// Every signature is compared, so the time taken says nothing about which one matched.
		matched = hmac.Equal(sig, want) || matched
	}
	if !matched {
		return ErrSignatureInvalid
	}
	if d := now.Sub(at); d > Window || d < -Window {
		return ErrTimestampOutOfWindow
	}
	return nil
}
