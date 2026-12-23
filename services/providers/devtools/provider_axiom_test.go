package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const axiomTestCredentials = `{"apiKey":"test-token"}`

func TestAxiomActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotAuth string
	var gotBody map[string]any
	status := http.StatusOK
	body := ""
	executor := newAxiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		gotBody = nil
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	ctx := context.Background()

	status, body = http.StatusOK, `[{"id":"ds-1","name":"events"}]`
	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "axiom.list_datasets", Credentials: axiomTestCredentials})
	if err != nil {
		t.Fatalf("list_datasets: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/v2/datasets" || gotAuth != "Bearer test-token" {
		t.Fatalf("list request = %s %s auth %s", gotMethod, gotPath, gotAuth)
	}
	if datasets := out.(map[string]any)["datasets"].([]any); len(datasets) != 1 {
		t.Fatalf("datasets = %#v", datasets)
	}

	status, body = http.StatusOK, `{"id":"ds-1","name":"events"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "axiom.get_dataset",
		Input:       map[string]any{"dataset_id": "events"},
		Credentials: axiomTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_dataset: %v", err)
	}
	if gotPath != "/v2/datasets/events" {
		t.Fatalf("get path = %s", gotPath)
	}
	if dataset := out.(map[string]any)["dataset"].(map[string]any); dataset["id"] != "ds-1" {
		t.Fatalf("dataset = %#v", dataset)
	}

	status, body = http.StatusOK, `{"id":"ds-2","name":"logs"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "axiom.create_dataset",
		Input: map[string]any{
			"name":               "logs",
			"description":        "log data",
			"retentionDays":      float64(30),
			"useRetentionPeriod": true,
			"referrer":           "docs",
		},
		Credentials: axiomTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_dataset: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v2/datasets" || gotQuery != "referrer=docs" {
		t.Fatalf("create request = %s %s?%s", gotMethod, gotPath, gotQuery)
	}
	if gotBody["name"] != "logs" || gotBody["description"] != "log data" || gotBody["retentionDays"] != float64(30) || gotBody["useRetentionPeriod"] != true {
		t.Fatalf("create body = %#v", gotBody)
	}
	if dataset := out.(map[string]any)["dataset"].(map[string]any); dataset["id"] != "ds-2" {
		t.Fatalf("created dataset = %#v", dataset)
	}

	status, body = http.StatusNoContent, ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "axiom.delete_dataset",
		Input:       map[string]any{"dataset_id": "ds-2"},
		Credentials: axiomTestCredentials,
	})
	if err != nil {
		t.Fatalf("delete_dataset: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/v2/datasets/ds-2" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete = %s %s %#v", gotMethod, gotPath, out)
	}

	status, body = http.StatusOK, `{"datasetNames":["events"],"format":"tabular","status":{"rowsMatched":3},"something":1}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "axiom.run_apl_query",
		Input:       map[string]any{"apl": "['events'] | count", "nocache": true},
		Credentials: axiomTestCredentials,
	})
	if err != nil {
		t.Fatalf("run_apl_query: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/datasets/_apl" || gotQuery != "format=tabular&nocache=true" {
		t.Fatalf("apl request = %s %s?%s", gotMethod, gotPath, gotQuery)
	}
	if gotBody["apl"] != "['events'] | count" {
		t.Fatalf("apl body = %#v", gotBody)
	}
	result := out.(map[string]any)
	if result["format"] != "tabular" || len(result["datasetNames"].([]string)) != 1 {
		t.Fatalf("apl result = %#v", result)
	}
}

func TestAxiomInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAxiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "axiom.get_dataset",
		Credentials: axiomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAxiomUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAxiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "axiom.list_datasets",
		Credentials: axiomTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if err.Error() != "slow down" {
		t.Fatalf("message = %q", err.Error())
	}
}

func TestAxiomCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAxiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "axiom.list_datasets"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func newAxiomTestExecutor(t *testing.T, handler http.HandlerFunc) *axiomExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAxiomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}
