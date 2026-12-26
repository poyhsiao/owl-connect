package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clerkTestCredentials = `{"apiKey":"test-key"}`

func newClerkTestExecutor(t *testing.T, handler http.HandlerFunc) *clerkExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClerkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestClerkListUsers(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotAuth string
	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAuth = r.URL.Query(), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"data":[{"id":"user_1"}],"total_count":9}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "clerk.list_users",
		Input: map[string]any{
			"email_address": []any{"a@example.com", "b@example.com"},
			"limit":         float64(2),
		},
		Credentials: clerkTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("auth = %q", gotAuth)
	}
	if values := gotQuery["email_address"]; len(values) != 2 || values[0] != "a@example.com" {
		t.Errorf("email_address = %v", values)
	}
	if gotQuery.Get("limit") != "2" {
		t.Errorf("query = %v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["total_count"] != 9 || len(payload["users"].([]any)) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestClerkCreateUserCompactsBody(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/users" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"user_1"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clerk.create_user",
		Input:       map[string]any{"first_name": "Ada", "last_name": nil, "public_metadata": map[string]any{"role": "admin", "empty": nil}},
		Credentials: clerkTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_user: %v", err)
	}
	if _, present := gotBody["last_name"]; present {
		t.Errorf("last_name should be dropped: %#v", gotBody)
	}
	if gotBody["public_metadata"].(map[string]any)["role"] != "admin" {
		t.Fatalf("body = %#v", gotBody)
	}
}

func TestClerkBanUser(t *testing.T) {
	t.Parallel()

	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/users/user_1/ban" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"user_1","banned":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clerk.ban_user",
		Input:       map[string]any{"user_id": "user_1"},
		Credentials: clerkTestCredentials,
	})
	if err != nil {
		t.Fatalf("ban_user: %v", err)
	}
	if out.(map[string]any)["user"].(map[string]any)["banned"] != true {
		t.Fatalf("payload = %#v", out)
	}
}

func TestClerkInputErrors(t *testing.T) {
	t.Parallel()

	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing user", "clerk.get_user", map[string]any{}},
		{"missing delete user", "clerk.delete_user", map[string]any{}},
		{"missing ban user", "clerk.ban_user", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: clerkTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestClerkUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":[{"message":"boom test-key"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "clerk.count_users",
		Input:       map[string]any{"query": "ada"},
		Credentials: clerkTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "boom [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestClerkCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clerk.count_users", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestClerkUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewClerkExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clerk.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
