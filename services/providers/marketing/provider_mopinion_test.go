package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mopinionTestCredentials = `{"publicKey":"test-public-key","signatureToken":"test-signature-token"}`

func newMopinionTestExecutor(t *testing.T, handler http.HandlerFunc) *mopinionExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMopinionExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestMopinionActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
	}{
		{action: "mopinion.get_account", input: map[string]any{}, path: "/account", key: "account"},
		{action: "mopinion.get_report", input: map[string]any{"reportId": "r1"}, path: "/reports/r1", key: "report"},
		{action: "mopinion.get_dataset", input: map[string]any{"datasetId": "d1"}, path: "/datasets/d1", key: "dataset"},
		{action: "mopinion.list_deployments", input: map[string]any{"page": 2}, path: "/deployments", key: "deployments"},
		{action: "mopinion.get_deployment", input: map[string]any{"deploymentId": "p1"}, path: "/deployments/p1", key: "deployment"},
		{action: "mopinion.list_dataset_feedback", input: map[string]any{"datasetId": "d1", "filters": map[string]any{"rating": "5"}}, path: "/datasets/d1/feedback", key: "feedback"},
		{action: "mopinion.get_dataset_feedback", input: map[string]any{"datasetId": "d1", "feedbackId": "f1"}, path: "/datasets/d1/feedback/f1", key: "feedback"},
		{action: "mopinion.list_report_feedback", input: map[string]any{"reportId": "r1"}, path: "/reports/r1/feedback", key: "feedback"},
		{action: "mopinion.get_report_feedback", input: map[string]any{"reportId": "r1", "feedbackId": "f1"}, path: "/reports/r1/feedback/f1", key: "feedback"},
		{action: "mopinion.list_dataset_fields", input: map[string]any{"datasetId": "d1"}, path: "/datasets/d1/fields", key: "fields"},
		{action: "mopinion.list_report_fields", input: map[string]any{"reportId": "r1"}, path: "/reports/r1/fields", key: "fields"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newMopinionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("unexpected request: %s %s (want %s)", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("version") != mopinionAPIVersion {
					t.Errorf("missing version header")
				}
				if want := mopinionAuthToken(mopinionCredential{PublicKey: "test-public-key", SignatureToken: "test-signature-token"}, tc.path); r.Header.Get("x-auth-token") != want {
					t.Errorf("x-auth-token = %q, want %q", r.Header.Get("x-auth-token"), want)
				}
				if tc.action == "mopinion.list_dataset_feedback" && r.URL.Query().Get("filter[rating]") != "5" {
					t.Errorf("missing filter query: %s", r.URL.RawQuery)
				}
				w.Header().Set("content-type", "application/json")
				if strings.HasPrefix(tc.action, "mopinion.list_") {
					_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"_meta":{"total":1}}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"1","name":"Acme"}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: mopinionTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if strings.HasPrefix(tc.action, "mopinion.list_") {
				items, ok := record[tc.key].([]any)
				if !ok || len(items) != 1 || record["meta"] == nil {
					t.Fatalf("Execute(%s) = %#v", tc.action, result)
				}
				return
			}
			item, ok := record[tc.key].(map[string]any)
			if !ok || item["id"] != "1" {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestMopinionValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newMopinionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.get_account", Credentials: `{"publicKey":"a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.get_report", Credentials: mopinionTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.unknown", Credentials: mopinionTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newMopinionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"title":"test-signature-token rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.get_account", Credentials: mopinionTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-signature-token") {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newMopinionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`not json`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mopinion.get_account", Credentials: mopinionTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
