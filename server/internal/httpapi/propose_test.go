package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

// proposingRunner answers every command as a Proposal, keeping the rationale it was given.
type proposingRunner struct {
	reg       *command.Registry
	rationale string
	runs      int
}

func (p *proposingRunner) Registry() *command.Registry { return p.reg }

func (p *proposingRunner) Run(_ context.Context, _ *command.Actor, name string, _ any, opts command.Options) (command.Result, error) {
	p.runs++
	p.rationale = opts.Rationale
	return command.Result{Proposed: true, Output: command.Proposal{
		ID: uuid.Must(uuid.NewV7()), Command: name, Input: json.RawMessage(`{}`), Rationale: opts.Rationale,
		BusinessLines: []uuid.UUID{}, Preview: command.ProposalPreview{Result: json.RawMessage(`{}`), Entities: []command.EntityRef{}},
		Status: command.ProposalPending,
	}}, nil
}

func proposingServer(t *testing.T) (*httptest.Server, *proposingRunner) {
	t.Helper()
	run := &proposingRunner{reg: testRegistry()}
	r := chi.NewRouter()
	agent := command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: uuid.Must(uuid.NewV7()), Role: command.RoleMember, Lines: command.AllLines()}
	httpapi.Mount(r, run, func(*http.Request) (command.Actor, error) { return agent, nil }, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, run
}

func postWith(t *testing.T, srv *httptest.Server, name string, header http.Header) (status int, body []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+name, strings.NewReader(`{"name":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

// A command the layer turned into a Proposal is answered 202 with {proposal} (docs/SPEC.md R-3.12.4).
func TestProposalIsAccepted(t *testing.T) {
	srv, _ := proposingServer(t)
	status, body := postWith(t, srv, "counter.bump", http.Header{})
	var out struct {
		Proposal command.Proposal `json:"proposal"`
	}
	if err := json.Unmarshal(body, &out); err != nil || status != http.StatusAccepted || out.Proposal.Command != "counter.bump" || out.Proposal.Status != command.ProposalPending {
		t.Errorf("%d %s", status, body)
	}
}

// CRM-Rationale carries the agent's reason percent-encoded: whatever UTF-8 text it is, the layer gets
// it back exactly; a header that is not percent-encoding is 422 invalid_rationale, nothing run
// (R-3.12.3).
func TestRationaleHeader(t *testing.T) {
	srv, run := proposingServer(t)
	rapid.Check(t, func(rt *rapid.T) {
		text := rapid.StringN(1, 200, -1).Draw(rt, "rationale")
		status, body := postWith(t, srv, "counter.bump", http.Header{httpapi.HeaderRationale: {url.PathEscape(text)}})
		if status != http.StatusAccepted || run.rationale != text {
			rt.Fatalf("%q: %d %s, the layer got %q", text, status, body, run.rationale)
		}
	})
	before := run.runs
	status, body := postWith(t, srv, "counter.bump", http.Header{httpapi.HeaderRationale: {"100%"}})
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &p); err != nil || status != http.StatusUnprocessableEntity || p.Code != command.ErrInvalidRationale.Code || run.runs != before {
		t.Errorf("a malformed rationale: %d %s", status, body)
	}
}

// Only a data command takes CRM-Rationale (R-3.12.3): another ignores the header, even a malformed
// one, as its contract names no such header and no invalid_rationale.
func TestRationaleHeaderOnlyForDataCommands(t *testing.T) {
	srv, run := proposingServer(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.CommandPathPrefix+"counter.reset_all", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpapi.HeaderRationale, "100%")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnprocessableEntity || run.runs != 1 || run.rationale != "" {
		t.Errorf("counter.reset_all with a malformed rationale: %d, %d runs, rationale %q", resp.StatusCode, run.runs, run.rationale)
	}
}

// A data command's 202 declares Idempotent-Replayed as its 200 does, and only a data command's 422
// names the CRM-Rationale and invalid_rationale, the header only it declares.
func TestProposalResponsesInTheSpec(t *testing.T) {
	data, err := httpapi.Spec(testRegistry())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name string `yaml:"name"`
			} `yaml:"parameters"`
			Responses map[string]struct {
				Description string         `yaml:"description"`
				Headers     map[string]any `yaml:"headers"`
			} `yaml:"responses"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]bool{"counter.bump": true, "counter.reset_all": false} {
		op := doc.Paths[httpapi.CommandPathPrefix+name]["post"]
		declared := false
		for _, p := range op.Parameters {
			declared = declared || p.Name == httpapi.HeaderRationale
		}
		names := strings.Contains(op.Responses["422"].Description, "invalid_rationale")
		if declared != data || names != data {
			t.Errorf("%s: declares CRM-Rationale %v, its 422 names invalid_rationale %v; want %v", name, declared, names, data)
		}
		accepted, ok := op.Responses["202"]
		switch {
		case ok != data:
			t.Errorf("%s: a 202 %v, want %v", name, ok, data)
		case data && accepted.Headers[httpapi.HeaderReplayed] == nil:
			t.Errorf("%s: the 202 declares no %s: %v", name, httpapi.HeaderReplayed, accepted.Headers)
		}
	}
}
