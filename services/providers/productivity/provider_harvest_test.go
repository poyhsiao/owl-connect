package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const harvestTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newHarvestTestExecutor(t *testing.T, handler http.HandlerFunc) *HarvestExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHarvestExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestHarvestActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "harvest.get_client", input: map[string]any{"clientId": 1, "projectId": 1, "taskId": 1}},
		{action: "harvest.get_current_user", input: map[string]any{"projectId": 1, "taskId": 1}},
		{action: "harvest.create_time_entry", input: map[string]any{"projectId": 1, "spentDate": "sample", "taskId": 1}},
		{action: "harvest.delete_time_entry", input: map[string]any{"projectId": 1, "taskId": 1, "timeEntryId": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newHarvestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: harvestTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestHarvestTokenExchange(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			if r.Form.Get("client_id") != "client-id" || r.Form.Get("client_secret") != "client-secret" {
				t.Errorf("unexpected client credentials: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer minted-secret" {
			t.Errorf("missing exchanged bearer auth: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	executor := NewHarvestExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "harvest.get_client",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"clientId": 1, "projectId": 1, "taskId": 1},
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
	record, ok := result.(map[string]any)
	if !ok || record["ok"] != true {
		t.Fatalf("token exchange result = %#v", result)
	}

	badServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_description":"client-secret rejected"}`))
	})
	bad := NewHarvestExecutor()
	bad.client, bad.baseURL = badServer.Client(), badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "harvest.get_client",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"clientId": 1, "projectId": 1, "taskId": 1},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestHarvestValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newHarvestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest.get_client", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest.get_client", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest.create_time_entry", Credentials: harvestTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest" + ".unknown", Credentials: harvestTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newHarvestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest.get_client", Credentials: harvestTestCredentials, Input: map[string]any{"clientId": 1, "projectId": 1, "taskId": 1}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newHarvestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "harvest.get_client", Credentials: harvestTestCredentials, Input: map[string]any{"clientId": 1, "projectId": 1, "taskId": 1}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
