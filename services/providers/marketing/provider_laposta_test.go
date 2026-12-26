package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLapostaExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, auth, contentType, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/v2/list" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"list":{"list_id":"l1","name":"News"}}]}`)
		case r.URL.Path == "/v2/list" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"list":{"list_id":"l2","name":"Created"}}`)
		case strings.HasPrefix(r.URL.Path, "/v2/list/"):
			_, _ = io.WriteString(w, `{"list":{"list_id":"l1","name":"News"}}`)
		case r.URL.Path == "/v2/member" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"member":{"member_id":"m+1","email":"a@example.com"}}]}`)
		case r.URL.Path == "/v2/member" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"member":{"member_id":"m2","email":"b@example.com"}}`)
		case strings.HasPrefix(r.URL.Path, "/v2/member/"):
			_, _ = io.WriteString(w, `{"member":{"member_id":"m+1","email":"a@example.com"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})
	executor := NewLapostaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"laposta-secret"}`

	for _, tc := range []struct {
		action, method, path, query, contentType string
		input                                    map[string]any
		outKey                                   string
	}{
		{"laposta.list_lists", http.MethodGet, "/v2/list", "", "", nil, "lists"},
		{"laposta.get_list", http.MethodGet, "/v2/list/l1", "", "", map[string]any{"list_id": "l1"}, "list"},
		{"laposta.create_list", http.MethodPost, "/v2/list", "", "application/x-www-form-urlencoded;charset=UTF-8", map[string]any{"name": "Created"}, "list"},
		{"laposta.update_list", http.MethodPost, "/v2/list/l1", "", "application/x-www-form-urlencoded;charset=UTF-8", map[string]any{"list_id": "l1", "remarks": "edited"}, "list"},
		{"laposta.list_members", http.MethodGet, "/v2/member", "list_id=l1&state=active", "", map[string]any{"list_id": "l1", "state": "active"}, "members"},
		{"laposta.get_member", http.MethodGet, "/v2/member/m%252B1", "list_id=l1", "", map[string]any{"list_id": "l1", "member_id": "m+1"}, "member"},
		{"laposta.create_member", http.MethodPost, "/v2/member", "", "application/x-www-form-urlencoded;charset=UTF-8", map[string]any{"list_id": "l1", "ip": "127.0.0.1", "email": "b@example.com"}, "member"},
		{"laposta.update_member", http.MethodPost, "/v2/member/m%252B1", "", "application/x-www-form-urlencoded;charset=UTF-8", map[string]any{"list_id": "l1", "member_id": "m+1", "email": "c@example.com"}, "member"},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.contentType != tc.contentType {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if last.auth != "Basic bGFwb3N0YS1zZWNyZXQ6" {
			t.Fatalf("%s auth = %q", tc.action, last.auth)
		}
		if out.(map[string]any)[tc.outKey] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	listOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laposta.list_lists", Credentials: credentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(listOut.(map[string]any)["lists"].([]any)) != 1 {
		t.Fatalf("list_lists out = %#v", listOut)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laposta.create_list", Credentials: credentials, Input: map[string]any{"name": "Created", "locked": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(last.body, "name=Created") || !strings.Contains(last.body, "locked=true") {
		t.Fatalf("create_list form = %q", last.body)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"laposta.get_list", nil},
		{"laposta.create_list", map[string]any{}},
		{"laposta.update_list", map[string]any{"list_id": "l1"}},
		{"laposta.list_members", nil},
		{"laposta.get_member", map[string]any{"list_id": "l1"}},
		{"laposta.create_member", map[string]any{"list_id": "l1"}},
		{"laposta.update_member", map[string]any{"list_id": "l1", "member_id": "m1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "laposta.list_lists"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laposta.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad laposta-secret or bGFwb3N0YS1zZWNyZXQ6"}}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laposta.list_lists", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "laposta-secret") || strings.Contains(err.Error(), "bGFwb3N0YS1zZWNyZXQ6") {
		t.Fatalf("error leaked secret: %v", err)
	}
}
