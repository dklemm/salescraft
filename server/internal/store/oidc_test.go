package store_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// domains are n distinct lower-case email domains.
func domains(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("d%d.example", i)
	}
	return out
}

// lineIDs are n distinct line ids.
func lineIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = uuid.Must(uuid.NewV7()).String()
	}
	return out
}

// The constraints of migration 31 that only the database enforces (docs/SPEC.md §4.5; task auth/01):
// a workspace's sign-in mode, password by default and nothing but password or oidc; at most one
// provider per workspace, its name trimmed and 1 to 60 characters, its issuer an https URL without
// user, query or fragment and at most 2048 characters, its sealed secret at most what the longest
// secret seals to, its allowed domains lower case and at most 50, and its newcomers' access all lines
// or up to 100 chosen ones, never both; its version at least 1. The app role changes neither a provider's workspace nor when it was made.
func TestOIDCConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }

	w, err := getWorkspace(t, s, ws)
	if err != nil || w.SignInMode != "password" {
		t.Fatalf("a new workspace's mode: %q %v", w.SignInMode, err)
	}
	wantCode(t, in("UPDATE workspaces SET sign_in_mode = 'saml' WHERE id = $1", ws), "23514", "an unknown sign-in mode")
	if err := in("UPDATE workspaces SET sign_in_mode = 'oidc' WHERE id = $1", ws); err != nil {
		t.Fatalf("the oidc mode: %v", err)
	}

	const insert = `INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id, client_secret_sealed, allowed_domains, newcomer_all_lines, newcomer_lines)
		VALUES ($1, $2, $3, $4, $5, $6::text[], $7, $8::uuid[])`
	good := []any{ws, "Acme SSO", "https://idp.example/realms/acme", "crm", []byte("sealed"), "{acme.example}", false, "{}"}
	with := func(i int, v any) []any {
		args := append([]any{}, good...)
		args[i] = v
		return args
	}
	for what, args := range map[string][]any{
		"a blank name":                  with(1, ""),
		"a name with spaces around":     with(1, " Acme "),
		"a name of 61 characters":       with(1, strings.Repeat("n", 61)),
		"an http issuer":                with(2, "http://idp.example"),
		"an issuer with a query":        with(2, "https://idp.example/?a=1"),
		"an issuer with a fragment":     with(2, "https://idp.example/#a"),
		"an issuer with a user":         with(2, "https://u@idp.example"),
		"an issuer without a host":      with(2, "https:///realm"),
		"an empty client id":            with(3, ""),
		"an empty sealed secret":        with(4, []byte{}),
		"an upper-case domain":          with(5, "{Acme.example}"),
		"all lines and chosen ones":     append(with(6, true)[:7], "{01a29bfc-5b28-79cb-927f-f3da3040fdf0}"),
		"a client id of 256 character":  with(3, strings.Repeat("c", 256)),
		"an issuer of 2068 characters":  with(2, "https://idp.example/"+strings.Repeat("r", 2048)),
		"a sealed secret of 2077 bytes": with(4, make([]byte, 2077)),
		"51 domains":                    with(5, "{"+strings.Join(domains(51), ",")+"}"),
		"101 newcomer lines":            with(7, "{"+strings.Join(lineIDs(101), ",")+"}"),
	} {
		wantCode(t, in(insert, args...), "23514", "a provider with "+what)
	}
	if err := in(insert, good...); err != nil {
		t.Fatalf("a provider: %v", err)
	}
	wantCode(t, in(insert, good...), "23505", "a second provider")
	wantCode(t, in("UPDATE oidc_providers SET version = 0 WHERE workspace_id = $1", ws), "23514", "version 0")
	// The largest seal oidc_provider.set makes: 512 characters of 4 bytes, the nonce and the tag.
	if err := in(`UPDATE oidc_providers SET client_secret_sealed = $2, allowed_domains = $3::text[], newcomer_lines = $4::uuid[]
		WHERE workspace_id = $1`, ws, make([]byte, 12+4*512+16), "{"+strings.Join(domains(50), ",")+"}", "{"+strings.Join(lineIDs(100), ",")+"}"); err != nil {
		t.Fatalf("a provider at the limits: %v", err)
	}
	if err := in("UPDATE oidc_providers SET client_secret_sealed = NULL, version = version + 1 WHERE workspace_id = $1", ws); err != nil {
		t.Fatalf("clearing the secret: %v", err)
	}
	for _, sql := range []string{
		"UPDATE oidc_providers SET created_at = now() WHERE workspace_id = $1",
		"UPDATE oidc_providers SET workspace_id = workspace_id WHERE workspace_id = $1",
	} {
		wantCode(t, in(sql, ws), "42501", sql)
	}
}
