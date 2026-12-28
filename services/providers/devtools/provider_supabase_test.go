package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const supabaseTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newSupabaseTestExecutor(t *testing.T, handler http.HandlerFunc) *SupabaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSupabaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSupabaseActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "supabase.download_storage_object", input: map[string]any{"bucketId": "sample", "objectPath": "sample", "projectRef": "sample"}},
		{action: "supabase.generate_typescript_types", input: map[string]any{"projectRef": "sample"}},
		{action: "supabase.create_project_api_key", input: map[string]any{"name": "sample", "projectRef": "sample", "type": "sample"}},
		{action: "supabase.delete_project_api_key", input: map[string]any{"apiKeyId": "sample", "projectRef": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newSupabaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: supabaseTestCredentials, Input: tc.input,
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

func TestSupabaseTokenExchange(t *testing.T) {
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
	executor := NewSupabaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "supabase.download_storage_object",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"bucketId": "sample", "objectPath": "sample", "projectRef": "sample"},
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
	bad := NewSupabaseExecutor()
	bad.client, bad.baseURL = badServer.Client(), badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "supabase.download_storage_object",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"bucketId": "sample", "objectPath": "sample", "projectRef": "sample"},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestSupabaseValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSupabaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase.download_storage_object", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase.download_storage_object", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase.create_project_api_key", Credentials: supabaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase" + ".unknown", Credentials: supabaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSupabaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase.download_storage_object", Credentials: supabaseTestCredentials, Input: map[string]any{"bucketId": "sample", "objectPath": "sample", "projectRef": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newSupabaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supabase.download_storage_object", Credentials: supabaseTestCredentials, Input: map[string]any{"bucketId": "sample", "objectPath": "sample", "projectRef": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
