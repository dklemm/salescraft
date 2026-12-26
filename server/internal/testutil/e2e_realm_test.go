package testutil_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/testutil"
)

// e2eCallback is crmd's callback in the e2e stack (scripts/e2e.sh's public URL and oidc.CallbackPath):
// the one redirect URI the overlay's crm-confidential accepts, so the browser journeys prove crmd
// sends the URI Settings › Sign-in shows.
const e2eCallback = "http://crm.e2e.test:8080/v1/auth/oidc/callback"

// The browser suite's realm, written out in deploy/compose.e2e.yml, is realmDefinition("crm"), the
// server's tests' realm: the same users and clients, but for crm-confidential's one redirect URI.
func TestE2ERealmIsTheServerTestsRealm(t *testing.T) {
	t.Parallel()
	overlay, err := os.ReadFile("../../../deploy/compose.e2e.yml")
	if err != nil {
		t.Fatal(err)
	}
	var got any
	if err := json.Unmarshal(realmHeredoc(t, overlay), &got); err != nil {
		t.Fatalf("the overlay's realm is not JSON: %v", err)
	}

	realm := testutil.RealmDefinition(testutil.KeycloakRealm)
	clients, ok := realm["clients"].([]map[string]any)
	if !ok {
		t.Fatalf("realmDefinition's clients are a %T", realm["clients"])
	}
	for _, client := range clients {
		if client["clientId"] == testutil.KeycloakConfidentialClient {
			client["redirectUris"] = []string{e2eCallback}
		}
	}
	if want := asJSON(t, realm); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploy/compose.e2e.yml's realm differs from realmDefinition:\n got %s\nwant %s", show(t, got), show(t, want))
	}
}

// realmHeredoc is the text between the overlay's `<<'REALM'` and its closing `REALM` line.
func realmHeredoc(t *testing.T, overlay []byte) []byte {
	t.Helper()
	var realm bytes.Buffer
	in, closed := false, false
	for sc := bufio.NewScanner(bytes.NewReader(overlay)); sc.Scan(); {
		line := sc.Text()
		switch {
		case !in && strings.Contains(line, "<<'REALM'"):
			in = true
		case in && strings.TrimSpace(line) == "REALM":
			in, closed = false, true
		case in:
			realm.WriteString(line + "\n")
		}
	}
	if !closed {
		t.Fatal("deploy/compose.e2e.yml has no <<'REALM' … REALM heredoc")
	}
	return realm.Bytes()
}

// asJSON is v as encoding/json decodes it into any, so it compares with a decoded document.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	doc, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(doc, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func show(t *testing.T, v any) string {
	t.Helper()
	doc, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(doc)
}
