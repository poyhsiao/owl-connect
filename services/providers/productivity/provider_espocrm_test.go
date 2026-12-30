package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func espocrmTestCredentials(baseURL string) string {
	return `{"apiKey":"secret-espo-key","baseUrl":"` + baseURL + `"}`
}

func newEspocrmTestExecutor(t *testing.T, handler http.HandlerFunc) (*espocrmExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEspocrmExecutor()
	executor.client = server.Client()

	return executor, espocrmTestCredentials(server.URL)
}

func TestEspocrmRecordActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAPIKey string
	var gotQuery url.Values
	var gotBody map[string]any
	executor, credentials := newEspocrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAPIKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("X-Api-Key"), r.URL.Query()
		if r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"id":"1","name":"Ada"}`)
	})

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "espocrm.list_records",
		Input:       map[string]any{"entityType": "Contact", "maxSize": float64(5), "offset": float64(2)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list_records: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/v1/Contact" || gotAPIKey != "secret-espo-key" ||
		gotQuery.Get("maxSize") != "5" || gotQuery.Get("offset") != "2" {
		t.Errorf("list_records request = %s %s %v key=%q", gotMethod, gotPath, gotQuery, gotAPIKey)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.get_record", Input: map[string]any{"entityType": "Contact", "recordId": "1"}, Credentials: credentials,
	}); err != nil {
		t.Fatalf("get_record: %v", err)
	}
	if gotPath != "/api/v1/Contact/1" {
		t.Errorf("get_record path = %q", gotPath)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "espocrm.create_record",
		Input:       map[string]any{"entityType": "Contact", "data": map[string]any{"name": "Ada"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create_record: %v", err)
	}
	if gotMethod != http.MethodPost || gotBody["name"] != "Ada" {
		t.Errorf("create_record = %s %#v", gotMethod, gotBody)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "espocrm.update_record",
		Input:       map[string]any{"entityType": "Contact", "recordId": "1", "data": map[string]any{"name": "Ada2"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update_record: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/v1/Contact/1" {
		t.Errorf("update_record = %s %s", gotMethod, gotPath)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.delete_record", Input: map[string]any{"entityType": "Contact", "recordId": "1"}, Credentials: credentials,
	}); err != nil {
		t.Fatalf("delete_record: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Errorf("delete_record method = %q", gotMethod)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.get_metadata", Input: map[string]any{"key": "entityDefs"}, Credentials: credentials,
	}); err != nil {
		t.Fatalf("get_metadata: %v", err)
	}
	if gotPath != "/api/v1/metadata" || gotQuery.Get("key") != "entityDefs" {
		t.Errorf("get_metadata = %s %v", gotPath, gotQuery)
	}
}

func TestEspocrmValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor, credentials := newEspocrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.list_records", Input: map[string]any{}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.get_app_user", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.get_app_user", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad, credentials := newEspocrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errorMessage":"invalid secret-espo-key"}`)
	})
	_, err = bad.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "espocrm.get_app_user", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-espo-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
