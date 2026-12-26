package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const workiomTestCredentials = `{"apiKey":"workiom-secret"}`

func newWorkiomTestExecutor(t *testing.T, handler http.HandlerFunc) *workiomExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkiomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWorkiomActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody string
	executor := newWorkiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("X-Api-Key"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch r.URL.Path {
		case "/api/services/app/Apps/GetAll":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":1,"name":"App"}]}`))
		case "/api/services/app/Lists/GetAll":
			_, _ = w.Write([]byte(`{"success":true,"result":{"items":[{"id":2}],"totalCount":1}}`))
		case "/api/services/app/Lists/Get":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":2,"name":"Contacts"}}`))
		case "/api/services/app/Data/All":
			_, _ = w.Write([]byte(`{"success":true,"result":{"items":[{"id":3}],"totalCount":1}}`))
		case "/api/services/app/Data/Create":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":4}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.list_apps", Credentials: workiomTestCredentials,
	})
	if err != nil || gotKey != "workiom-secret" || gotPath != "/api/services/app/Apps/GetAll" ||
		len(out.(map[string]any)["apps"].([]any)) != 1 {
		t.Fatalf("list_apps: err=%v key=%s path=%s out=%#v", err, gotKey, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.list_lists", Credentials: workiomTestCredentials,
		Input: map[string]any{"appId": "1"},
	})
	if err != nil || gotQuery != "appId=1" || out.(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("list_lists: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.get_list_metadata", Credentials: workiomTestCredentials,
		Input: map[string]any{"listId": "2", "expand": []any{"fields", "views"}},
	})
	if err != nil || !strings.Contains(gotQuery, "id=2") || !strings.Contains(gotQuery, "expand=fields%2Cviews") ||
		out.(map[string]any)["list"].(map[string]any)["name"] != "Contacts" {
		t.Fatalf("get_list_metadata: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.list_records", Credentials: workiomTestCredentials,
		Input: map[string]any{"listId": "2", "maxResultCount": float64(10)},
	})
	if err != nil || gotMethod != http.MethodPost || !strings.Contains(gotBody, `"listId":"2"`) ||
		len(out.(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("list_records: err=%v method=%s body=%s out=%#v", err, gotMethod, gotBody, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.create_record", Credentials: workiomTestCredentials,
		Input: map[string]any{"listId": "2", "record": map[string]any{"name": "Ada"}},
	})
	if err != nil || gotQuery != "listId=2" || gotBody != `{"name":"Ada"}` ||
		out.(map[string]any)["record"].(map[string]any)["id"] != float64(4) {
		t.Fatalf("create_record: err=%v query=%s body=%s out=%#v", err, gotQuery, gotBody, out)
	}
}

func TestWorkiomValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkiomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid key workiom-secret"}`))
	})

	for _, action := range []string{"workiom.list_lists", "workiom.get_list_metadata", "workiom.list_records", "workiom.create_record"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workiomTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.create_record", Input: map[string]any{"listId": "2", "record": "bad"},
		Credentials: workiomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.list_apps", Credentials: workiomTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workiom-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workiom.list_apps", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiom.unknown", Credentials: workiomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
