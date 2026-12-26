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

const lightfieldTestCredentials = `{"apiKey":"lf-secret"}`

func newLightfieldTestExecutor(t *testing.T, handler http.HandlerFunc) *lightfieldExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLightfieldExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLightfieldActions(t *testing.T) {
	t.Parallel()

	executor := newLightfieldTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer lf-secret" || r.Header.Get("lightfield-version") == "" {
			t.Errorf("headers=%v", r.Header)
		}
		switch r.URL.Path {
		case "/v1/auth/validate":
			_, _ = io.WriteString(w, `{"active":true,"subjectType":"user","tokenType":"api_key","scopes":["read"]}`)
		case "/v1/objects":
			_, _ = io.WriteString(w, `{"data":[{"slug":"projects"}]}`)
		case "/v1/objects/projects":
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"x1"}],"object":"list","totalCount":1}`)
		case "/v1/objects/projects/values/x1":
			_, _ = io.WriteString(w, `{"id":"x1"}`)
		case "/v1/accounts":
			_, _ = io.WriteString(w, `{"data":[{"id":"a1"}],"object":"list","totalCount":1}`)
		case "/v1/accounts/a1":
			_, _ = io.WriteString(w, `{"id":"a1"}`)
		case "/v1/contacts", "/v1/opportunities":
			_, _ = io.WriteString(w, `{"data":[],"object":"list","totalCount":0}`)
		case "/v1/contacts/c1", "/v1/opportunities/o1":
			_, _ = io.WriteString(w, `{"id":"x"}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"lightfield.get_api_key_metadata", "lightfield.list_object_definitions",
		"lightfield.list_custom_object_records", "lightfield.get_custom_object_record",
		"lightfield.list_accounts", "lightfield.get_account", "lightfield.list_contacts",
		"lightfield.get_contact", "lightfield.list_opportunities", "lightfield.get_opportunity",
	} {
		input := map[string]any{}
		switch action {
		case "lightfield.list_custom_object_records", "lightfield.get_custom_object_record":
			input["entitySlug"] = "projects"
		}
		if action == "lightfield.list_custom_object_records" {
			input["limit"] = float64(5)
		}
		if strings.Contains(action, ".get_") && action != "lightfield.get_api_key_metadata" {
			input["id"] = "x1"
			switch action {
			case "lightfield.get_account":
				input["id"] = "a1"
			case "lightfield.get_contact":
				input["id"] = "c1"
			case "lightfield.get_opportunity":
				input["id"] = "o1"
			}
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lightfieldTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLightfieldInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLightfieldTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"lf-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "lightfield.get_account", Credentials: lightfieldTestCredentials},
		{ActionID: "lightfield.get_custom_object_record", Credentials: lightfieldTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lightfield.get_api_key_metadata", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lightfield.get_api_key_metadata", Credentials: lightfieldTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lf-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
