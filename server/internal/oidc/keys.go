package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// How long a provider's keys are kept (docs/SPEC.md R-4.5.26).
const (
	// KeysMaxAge is how long a provider's keys are used before they are read again.
	KeysMaxAge = time.Hour
	// KeysRefetchInterval is how often, at most, a token naming a key the set does not hold makes it
	// read the keys again: a stream of made-up key ids cannot make crmd hammer the provider.
	KeysRefetchInterval = time.Minute
)

var (
	// errKeysUnreachable: the provider's keys could not be read (a failed dependency).
	errKeysUnreachable = errors.New("oidc: the provider's keys could not be read")
	// errNoKey: no key of the provider verifies the token's signature (an invalid token).
	errNoKey = errors.New("oidc: no key of the provider verifies the token")
)

// signatureAlgorithms are the algorithms a signature is parsed with: the asymmetric ones go-oidc
// supports. The verifier narrows them to those the provider's discovery document names.
var signatureAlgorithms = []jose.SignatureAlgorithm{
	jose.RS256, jose.RS384, jose.RS512, jose.ES256, jose.ES384, jose.ES512, jose.PS256, jose.PS384, jose.PS512, jose.EdDSA,
}

// supportedAlgorithm reports whether a signature algorithm a discovery document names is one of
// signatureAlgorithms.
func supportedAlgorithm(name string) bool {
	return slices.Contains(signatureAlgorithms, jose.SignatureAlgorithm(name))
}

// keyCache holds the key sets of the providers in use, by their jwks_uri.
type keyCache struct {
	client *http.Client
	now    func() time.Time
	tracer trace.Tracer

	mu   sync.Mutex
	sets map[string]*keySet
}

func newKeyCache(client *http.Client, now func() time.Time, tracer trace.Tracer) *keyCache {
	return &keyCache{client: client, now: now, tracer: tracer, sets: map[string]*keySet{}}
}

// set is the key set at the URL, made on first use; past maxCached sets the cache starts afresh.
func (c *keyCache) set(url string) *keySet {
	c.mu.Lock()
	defer c.mu.Unlock()
	if k, ok := c.sets[url]; ok {
		return k
	}
	if len(c.sets) >= maxCached {
		c.sets = map[string]*keySet{}
	}
	k := &keySet{url: url, cache: c}
	c.sets[url] = k
	return k
}

// keySet is one provider's signing keys (its jwks_uri), the go-oidc KeySet its verifier checks
// signatures with (through go-jose). The keys are read when first needed, again after KeysMaxAge, and
// when a token names a key id the set does not hold, at most once per KeysRefetchInterval (a provider
// that rotated its keys). They are read only by prepare, before the verification, so a provider that
// cannot be reached (errKeysUnreachable) is told apart from a token no key verifies.
//
// go-oidc's RemoteKeySet reads the keys again for every unknown key id, and its error says no more than
// a text, so it is not used.
type keySet struct {
	url   string
	cache *keyCache

	mu      sync.Mutex
	keys    []jose.JSONWebKey
	fetched time.Time // the last successful read; zero: none yet
}

// prepare reads the provider's keys if the set has none yet, they are older than KeysMaxAge, or the
// token names a key the set does not hold and the last read is KeysRefetchInterval old.
func (k *keySet) prepare(ctx context.Context, rawToken string) error {
	kid := keyID(rawToken)
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.cache.now()
	stale := k.fetched.IsZero() || now.Sub(k.fetched) >= KeysMaxAge
	unknown := kid != "" && !slices.ContainsFunc(k.keys, func(key jose.JSONWebKey) bool { return key.KeyID == kid }) &&
		now.Sub(k.fetched) >= KeysRefetchInterval
	if !stale && !unknown {
		return nil
	}
	keys, err := k.fetch(ctx)
	if err != nil {
		return err
	}
	k.keys, k.fetched = keys, now
	return nil
}

func (k *keySet) fetch(ctx context.Context) ([]jose.JSONWebKey, error) {
	ctx, span := k.cache.tracer.Start(ctx, "oidc.keys", trace.WithAttributes(attribute.String("oidc.jwks_uri", k.url)))
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, publicfetch.Timeout)
	defer cancel()
	set, err := k.get(ctx)
	if err != nil {
		span.SetStatus(codes.Error, "unreachable")
		return nil, fmt.Errorf("%w: %w", errKeysUnreachable, err)
	}
	span.SetAttributes(attribute.Int("oidc.keys", len(set.Keys)))
	return set.Keys, nil
}

func (k *keySet) get(ctx context.Context) (jose.JSONWebKeySet, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, http.NoBody)
	if err != nil {
		return jose.JSONWebKeySet{}, fmt.Errorf("the request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := k.cache.client.Do(req)
	if err != nil {
		return jose.JSONWebKeySet{}, fmt.Errorf("read the keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // a read body leaves nothing to close-check
	if resp.StatusCode != http.StatusOK {
		return jose.JSONWebKeySet{}, fmt.Errorf("read the keys: %s", resp.Status)
	}
	var set jose.JSONWebKeySet
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return jose.JSONWebKeySet{}, fmt.Errorf("decode the keys: %w", err)
	}
	return set, nil
}

// VerifySignature is the token's payload when one of the set's signing keys verifies its signature:
// the key with the token's key id, or each of them when it names none.
func (k *keySet) VerifySignature(_ context.Context, rawToken string) ([]byte, error) {
	jws, err := jose.ParseSignedCompact(rawToken, signatureAlgorithms)
	if err != nil {
		return nil, fmt.Errorf("oidc: parse the token: %w", err)
	}
	if len(jws.Signatures) != 1 {
		return nil, errNoKey
	}
	kid := jws.Signatures[0].Header.KeyID
	k.mu.Lock()
	keys := slices.Clone(k.keys)
	k.mu.Unlock()
	for i := range keys {
		key := &keys[i]
		if key.Use == "enc" || (kid != "" && key.KeyID != kid) {
			continue
		}
		if payload, err := jws.Verify(key); err == nil {
			return payload, nil
		}
	}
	return nil, errNoKey
}

// keyID is the key id a token's signature names; "" when it names none or is no signed token.
func keyID(rawToken string) string {
	jws, err := jose.ParseSignedCompact(rawToken, signatureAlgorithms)
	if err != nil || len(jws.Signatures) != 1 {
		return ""
	}
	return jws.Signatures[0].Header.KeyID
}
