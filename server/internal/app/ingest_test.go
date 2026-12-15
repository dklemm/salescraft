package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Product ingest is on only when the server is given WithIngest with a server key: ingest_key.create
// derives the secret then, and refuses with ingest_not_configured otherwise. The ingest endpoint is on
// the workspace's host either way, and answers 503 ingest_unavailable while it cannot record events
// (docs/SPEC.md §3.10, §4.6).
func TestIngestIsOnlyOnWithTheServerKey(t *testing.T) {
	sc := newSessionClient(t)
	ws := sc.out.Workspace.ID
	system := &command.Actor{Kind: command.ActorSystem, Workspace: ws}
	on := command.NewLayer(sc.st, Commands(sc.svc, WithIngest(sc.st, ingest.NewSecrets(bytes.Repeat([]byte{1}, 32)))))
	off := command.NewLayer(sc.st, Commands(sc.svc))

	run := func(l *command.Layer, name string, in any) (command.Result, error) {
		return l.Run(t.Context(), system, name, in, command.Options{})
	}
	res, err := run(on, "business_line.create", workspace.CreateBusinessLineInput{Name: "Product-led"})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := res.Output.(workspace.BusinessLine)
	res, err = run(on, "product.create", pipeline.CreateProductInput{BusinessLineID: line.ID, Name: "App"})
	if err != nil {
		t.Fatal(err)
	}
	product, _ := res.Output.(pipeline.Product)

	res, err = run(on, "ingest_key.create", ingest.CreateKeyInput{ProductID: product.ID, Name: "Production"})
	if err != nil {
		t.Fatalf("with the server key: %v", err)
	}
	key, _ := res.Output.(ingest.CreatedSigningKey)
	if len(key.Secret) != 48 {
		t.Errorf("secret %q", key.Secret)
	}
	_, err = run(off, "ingest_key.create", ingest.CreateKeyInput{ProductID: product.ID, Name: "Staging"})
	if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Code != ingest.ErrNotConfigured.Code {
		t.Errorf("ingest_key.create without the server key: %v, want ingest_not_configured", err)
	}

	// ingest.record runs as the key; the lead's signals are then read over GET /v1/leads/{id}/signals.
	keyActor := &command.Actor{Kind: command.ActorIntegration, ID: key.ID, Workspace: ws, Lines: command.OnlyLines(line.ID), Scope: []string{ingest.RecordCommand}}
	ev := ingest.ProductEvent{ID: "evt_1", Type: ingest.TypeSignup, OccurredAt: time.Now(), User: ingest.ProductUser{ExternalID: "u_1", Email: "ada@example.com"}}
	res, err = on.Run(t.Context(), keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: product.ID, BusinessLineID: line.ID, Event: ev}, command.Options{})
	if err != nil {
		t.Fatalf("ingest.record: %v", err)
	}
	recorded, _ := res.Output.(ingest.RecordOutput)
	status, body := sc.query("/v1/leads/" + recorded.LeadID.String() + "/signals")
	if signals, _ := body["signals"].([]any); status != http.StatusOK || len(signals) != 1 {
		t.Errorf("GET signals: %d %v", status, body)
	}

	status, body = sc.query("/v1/products/" + product.ID.String() + "/ingest-keys")
	keys, _ := body["ingestKeys"].([]any)
	if status != http.StatusOK || len(keys) != 1 {
		t.Fatalf("GET ingest-keys: %d %v", status, body)
	}
	if k, _ := keys[0].(map[string]any); k["secret"] != nil || k["secretHint"] == nil {
		t.Errorf("listed key %v", k)
	}

	srv := sc.f.server(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+ingest.Path, bytes.NewReader([]byte(`{"events":[]}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = sc.out.Workspace.Slug + ".crm.test"
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var p httpapi.Problem
	_ = json.NewDecoder(resp.Body).Decode(&p)
	if resp.StatusCode != http.StatusServiceUnavailable || p.Code != "ingest_unavailable" || p.TraceID == "" {
		t.Errorf("POST %s without ingest: %d %+v", ingest.Path, resp.StatusCode, p)
	}
}
