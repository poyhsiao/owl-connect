package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const gumloopTestCredentials = `{"apiKey":"gl_secret","userId":"user_1"}`

func newGumloopTestExecutor(t *testing.T, handler http.HandlerFunc) *gumloopExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGumloopExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGumloopFlowListingAndRun(t *testing.T) {
	t.Parallel()

	var paths []string
	var body map[string]any
	executor := newGumloopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer gl_secret" || r.Header.Get("x-auth-key") != "user_1" {
			t.Errorf("headers = %#v", r.Header)
		}
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch r.URL.Path {
		case "/list_saved_items":
			_, _ = io.WriteString(w, `{"saved_items":[{"name":"Flow A"}]}`)
		case "/start_pipeline":
			_, _ = io.WriteString(w, `{"run_id":"run_1","saved_item_id":"flow_1","url":"https://gumloop.com/run_1"}`)
		case "/get_pl_run":
			_, _ = io.WriteString(w, `{"state":"COMPLETED","outputs":{"answer":42}}`)
		case "/kill_pipeline":
			_, _ = io.WriteString(w, `{"success":true,"run_id":"run_1"}`)
		default:
			_, _ = io.WriteString(w, `{"workbooks":[],"inputs":[],"log":[]}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.list_saved_flows", Credentials: gumloopTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["savedFlows"].([]any)) != 1 {
		t.Fatalf("list_saved_flows = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.start_flow_run", Credentials: gumloopTestCredentials,
		Input: map[string]any{"savedItemId": "flow_1", "inputs": map[string]any{"topic": "AI"}},
	})
	if err != nil || out.(map[string]any)["runId"] != "run_1" {
		t.Fatalf("start_flow_run = %#v, %v", out, err)
	}
	if body["saved_item_id"] != "flow_1" || body["topic"] != "AI" || body["user_id"] != "user_1" {
		t.Fatalf("body = %#v", body)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.get_run_details", Credentials: gumloopTestCredentials,
		Input: map[string]any{"runId": "run_1"},
	})
	if err != nil || out.(map[string]any)["state"] != "COMPLETED" {
		t.Fatalf("get_run_details = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.kill_flow_run", Credentials: gumloopTestCredentials,
		Input: map[string]any{"runId": "run_1"},
	})
	if err != nil || out.(map[string]any)["success"] != true {
		t.Fatalf("kill_flow_run = %#v, %v", out, err)
	}
	if len(paths) != 4 || !strings.HasPrefix(paths[1], "POST /start_pipeline") ||
		!strings.Contains(paths[2], "run_id=run_1") || paths[3] != "POST /kill_pipeline" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestGumloopValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGumloopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad token gl_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.list_run_history", Credentials: gumloopTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.get_input_schema", Credentials: gumloopTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.list_saved_flows", Credentials: gumloopTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "gl_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gumloop.list_saved_flows", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gumloop.unknown", Credentials: gumloopTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
