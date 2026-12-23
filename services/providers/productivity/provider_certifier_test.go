package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const certifierTestCredentials = `{"apiKey":"cert_test"}`

func certifierTestExecutor(t *testing.T, handler http.HandlerFunc) *certifierExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCertifierExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func certifierExecute(executor *certifierExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCertifierListGroups(t *testing.T) {
	t.Parallel()
	executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/groups" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("limit") != "5" {
			t.Errorf("query = %v", r.URL.Query())
		}
		if r.Header.Get("Authorization") != "Bearer cert_test" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("certifier-version") != certifierAPIVersion {
			t.Errorf("certifier-version = %q", r.Header.Get("certifier-version"))
		}
		_, _ = io.WriteString(w, `{"groups":[{"id":"g1","name":"Team"}],"pagination":{"next":"abc","prev":null}}`)
	})

	out, err := certifierExecute(executor, "certifier.list_groups", map[string]any{"limit": float64(5)}, certifierTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	groups, _ := result["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %#v", result)
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["next"] != "abc" {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestCertifierSearchCredentials(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/credentials/search" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"credentials":[{"id":"c1"}],"pagination":{"next":null,"prev":null}}`)
	})

	out, err := certifierExecute(executor, "certifier.search_credentials", map[string]any{
		"filter": map[string]any{"status": "issued"},
		"sort":   map[string]any{"property": "createdAt", "order": "desc"},
		"limit":  float64(10),
	}, certifierTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if _, ok := body["filter"].(map[string]any); !ok {
		t.Fatalf("body = %#v", body)
	}
	if body["limit"] != float64(10) {
		t.Fatalf("body limit = %#v", body["limit"])
	}
	result := out.(map[string]any)
	if len(result["credentials"].([]any)) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestCertifierCreateIssueSendCredential(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/credentials/create-issue-send" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"credential":{"id":"c1"}}`)
	})

	out, err := certifierExecute(executor, "certifier.create_issue_send_credential", map[string]any{
		"groupId":   "g1",
		"recipient": map[string]any{"name": "Ada", "email": "ada@example.com"},
	}, certifierTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if body["groupId"] != "g1" {
		t.Fatalf("body = %#v", body)
	}
	credential, _ := out.(map[string]any)["credential"].(map[string]any)
	if credential["id"] != "c1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestCertifierInvalidInput(t *testing.T) {
	t.Parallel()
	executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"filter": "nope"},
	} {
		_, err := certifierExecute(executor, "certifier.search_credentials", input, certifierTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{
		{},
		{"groupId": "g1"},
		{"recipient": map[string]any{"name": "Ada"}},
	} {
		_, err := certifierExecute(executor, "certifier.create_issue_send_credential", input, certifierTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "certifier.unknown", Credentials: certifierTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCertifierUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad token"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := certifierExecute(executor, "certifier.list_groups", nil, certifierTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCertifierCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := certifierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := certifierExecute(executor, "certifier.list_groups", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
