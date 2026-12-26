package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHoneyhiveActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hh-key"
	seen := map[string]string{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen[r.Method+" "+r.URL.Path] = "ok"
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/datasets":
			_, _ = w.Write([]byte(`{"datasets":[{"id":"ds1","name":"Eval"}]}`))
		case r.Method == "POST" && r.URL.Path == "/v1/datasets":
			_, _ = w.Write([]byte(`{"inserted":true,"result":{"insertedId":"ds2"}}`))
		case r.Method == "PUT" && r.URL.Path == "/v1/datasets/ds1":
			_, _ = w.Write([]byte(`{"result":{"id":"ds1","name":"New"}}`))
		case r.Method == "DELETE" && r.URL.Path == "/v1/datasets/ds1":
			_, _ = w.Write([]byte(`{"result":{"id":"ds1"}}`))
		case r.Method == "POST" && r.URL.Path == "/v1/datasets/ds1/datapoints":
			_, _ = w.Write([]byte(`{"inserted":true,"datapoint_ids":["dp1"]}`))
		case r.Method == "DELETE" && r.URL.Path == "/v1/datasets/ds1/datapoints/dp1":
			_, _ = w.Write([]byte(`{"dereferenced":true,"message":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := NewHoneyhiveExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	cases := []struct {
		action, key string
		input       map[string]any
	}{
		{"list_datasets", "GET /v1/datasets", map[string]any{"name": "Eval"}},
		{"create_dataset", "POST /v1/datasets", map[string]any{"name": "New"}},
		{"update_dataset", "PUT /v1/datasets/ds1", map[string]any{"datasetId": "ds1", "name": "New"}},
		{"delete_dataset", "DELETE /v1/datasets/ds1", map[string]any{"datasetId": "ds1"}},
		{"add_datapoints", "POST /v1/datasets/ds1/datapoints", map[string]any{"datasetId": "ds1", "data": []any{}, "mapping": map[string]any{"inputs": []any{"prompt"}}}},
		{"remove_datapoint", "DELETE /v1/datasets/ds1/datapoints/dp1", map[string]any{"datasetId": "ds1", "datapointId": "dp1"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeyhive." + tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := seen[tc.key]; !ok {
			t.Errorf("%s did not hit %s", tc.action, tc.key)
		}
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"update_dataset", map[string]any{}},
		{"add_datapoints", map[string]any{"datasetId": "ds1"}},
		{"remove_datapoint", map[string]any{"datasetId": "ds1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeyhive." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeyhive.list_datasets"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeyhive.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHoneyhiveErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hh-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"rate limit ` + secret + `"}`))
	})
	executor := NewHoneyhiveExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeyhive.list_datasets", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
