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
		if r.URL.Path != "/users" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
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
	payload, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("unexpected payload type %T: %#v", out, out)
	}
	users, ok := payload["users"].([]any)
	if !ok {
		t.Fatalf("unexpected users type %T: %#v", payload["users"], payload)
	}
	if payload["total_count"] != 9 || len(users) != 1 {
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
	metadata, ok := gotBody["public_metadata"].(map[string]any)
	if !ok {
		t.Fatalf("public_metadata = %#v", gotBody["public_metadata"])
	}
	if metadata["role"] != "admin" {
		t.Fatalf("body = %#v", gotBody)
	}
	if value, present := metadata["empty"]; !present || value != nil {
		t.Fatalf("nested null should be preserved: %#v", gotBody)
	}
}

func TestClerkUpdateUserMetadataPreservesNestedNulls(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/users/user_1/metadata" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"user_1"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "clerk.update_user_metadata",
		Input: map[string]any{
			"user_id":          "user_1",
			"public_metadata":  map[string]any{"role": "admin", "legacy": nil},
			"private_metadata": map[string]any{"obsolete": nil},
		},
		Credentials: clerkTestCredentials,
	})
	if err != nil {
		t.Fatalf("update_user_metadata: %v", err)
	}
	if _, present := gotBody["user_id"]; present {
		t.Errorf("user_id should be dropped: %#v", gotBody)
	}
	publicMetadata, ok := gotBody["public_metadata"].(map[string]any)
	if !ok {
		t.Fatalf("public_metadata = %#v", gotBody["public_metadata"])
	}
	if value, present := publicMetadata["legacy"]; !present || value != nil {
		t.Fatalf("public_metadata nested null missing: %#v", gotBody)
	}
	privateMetadata, ok := gotBody["private_metadata"].(map[string]any)
	if !ok {
		t.Fatalf("private_metadata = %#v", gotBody["private_metadata"])
	}
	if value, present := privateMetadata["obsolete"]; !present || value != nil {
		t.Fatalf("private_metadata nested null missing: %#v", gotBody)
	}
}

func TestClerkListUsersFetchesCountWhenMissing(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		body  string
		count string
	}{
		{
			name:  "array response",
			body:  `[{"id":"user_1"}]`,
			count: `{"total_count":9}`,
		},
		{
			name:  "object without total_count",
			body:  `{"data":[{"id":"user_1"}]}`,
			count: `{"total_count":9}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var countQuery url.Values
			executor := newClerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users":
					_, _ = io.WriteString(w, tc.body)
				case "/users/count":
					countQuery = r.URL.Query()
					_, _ = io.WriteString(w, tc.count)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "clerk.list_users",
				Input: map[string]any{
					"email_address": []any{"a@example.com"},
					"query":         "ada",
					"limit":         float64(1),
				},
				Credentials: clerkTestCredentials,
			})
			if err != nil {
				t.Fatalf("list_users: %v", err)
			}
			if countQuery.Get("query") != "ada" || len(countQuery["email_address"]) != 1 || countQuery["email_address"][0] != "a@example.com" {
				t.Fatalf("count query = %v", countQuery)
			}
			if _, present := countQuery["limit"]; present {
				t.Fatalf("count query should only include filters: %v", countQuery)
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("unexpected payload type %T: %#v", out, out)
			}
			users, ok := payload["users"].([]any)
			if !ok {
				t.Fatalf("unexpected users type %T: %#v", payload["users"], payload)
			}
			if payload["total_count"] != 9 || len(users) != 1 {
				t.Fatalf("payload = %#v", payload)
			}
		})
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
	payload, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("unexpected payload type %T: %#v", out, out)
	}
	user, ok := payload["user"].(map[string]any)
	if !ok {
		t.Fatalf("user = %#v", payload)
	}
	if user["banned"] != true {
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
