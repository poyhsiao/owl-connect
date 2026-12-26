package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jibbleTestCredentials = `{"apiKey":"secret"}`

func newJibbleTestExecutor(t *testing.T, handler http.HandlerFunc) *JibbleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &JibbleExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJibbleCollectionAndLocationActions(t *testing.T) {
	t.Parallel()

	executor := newJibbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/Organizations":
			_, _ = w.Write([]byte(`{"value":[{"id":"org-1","name":"Acme"}],"@odata.count":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/People":
			if r.URL.Query().Get("$top") != "5" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"value":[{"id":"p1"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/Locations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "Taipei" || body["status"] != "Active" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"loc-1","name":"Taipei"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/Locations(loc-1)":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/Locations(loc-1)":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.get_organizations", Credentials: jibbleTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_organizations: %v", err)
	}
	orgs := out.(map[string]any)
	if len(orgs["items"].([]any)) != 1 || orgs["count"] != float64(1) {
		t.Fatalf("orgs = %#v", orgs)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.list_members", Credentials: jibbleTestCredentials,
		Input: map[string]any{"top": 5},
	})
	if err != nil || len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list_members = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.create_location", Credentials: jibbleTestCredentials,
		Input: map[string]any{"name": "Taipei", "status": "Active"},
	})
	if err != nil || out.(map[string]any)["location"].(map[string]any)["id"] != "loc-1" {
		t.Fatalf("create_location = %#v, %v", out, err)
	}
	for _, action := range []string{"jibble.update_location", "jibble.delete_location"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: jibbleTestCredentials,
			Input: map[string]any{"locationId": "loc-1", "name": "New"},
		})
		if err != nil || out.(map[string]any)["ok"] != true {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

func TestJibbleValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newJibbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"token secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.delete_location", Credentials: jibbleTestCredentials,
		Input: map[string]any{"locationId": "a/b"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.update_location", Credentials: jibbleTestCredentials,
		Input: map[string]any{"locationId": "1", "status": "Unknown"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jibble.get_organizations", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.list_locations", Credentials: jibbleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jibble.unknown", Credentials: jibbleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
