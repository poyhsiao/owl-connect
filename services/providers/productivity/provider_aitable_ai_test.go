package productivity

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

const aitableTestCredentials = `{"apiKey":"tok"}`

func aitableTestExecutor(t *testing.T, handler http.HandlerFunc) *aitableExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &aitableExecutor{client: server.Client(), baseURL: server.URL}
}

func aitableExecute(executor *aitableExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAitableRequests(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var query url.Values
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, authorization = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		switch {
		case r.URL.Path == "/spaces":
			_, _ = io.WriteString(w, `{"success":true,"data":{"spaces":[{"id":"s1"},{"id":"s2"}]}}`)
		case r.URL.Path == "/spaces/sp1/nodes":
			_, _ = io.WriteString(w, `{"success":true,"data":{"nodes":[{"id":"n1"}]}}`)
		case r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"success":true,"data":true}`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"data":{"pageNum":1,"pageSize":2,"total":5,"records":[{"recordId":"r1"}]}}`)
		default:
			_, _ = io.WriteString(w, `{"success":true,"data":{"records":[{"recordId":"r1"}]}}`)
		}
	})
	executor := &aitableExecutor{client: server.Client(), baseURL: server.URL}

	out, err := aitableExecute(executor, "aitable_ai.list_spaces", map[string]any{}, aitableTestCredentials)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if method != http.MethodGet || path != "/spaces" || authorization != "Bearer tok" || len(out.(map[string]any)["spaces"].([]any)) != 2 {
		t.Fatalf("request = %s %s auth=%s out=%#v", method, path, authorization, out)
	}

	if _, err := aitableExecute(executor, "aitable_ai.list_nodes", map[string]any{"spaceId": "sp1"}, aitableTestCredentials); err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if path != "/spaces/sp1/nodes" {
		t.Fatalf("path = %s", path)
	}

	out, err = aitableExecute(executor, "aitable_ai.list_records", map[string]any{"datasheetId": "d1", "pageSize": 2, "pageNum": 1, "viewId": "v1"}, aitableTestCredentials)
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	if query.Get("pageSize") != "2" || query.Get("pageNum") != "1" || query.Get("viewId") != "v1" {
		t.Fatalf("query = %s", query.Encode())
	}
	if out.(map[string]any)["total"] != 5 {
		t.Fatalf("out = %#v", out)
	}

	out, err = aitableExecute(executor, "aitable_ai.create_records", map[string]any{
		"datasheetId": "d1",
		"records":     []any{map[string]any{"fields": map[string]any{"Name": "A"}}},
		"fieldKey":    "name",
	}, aitableTestCredentials)
	if err != nil {
		t.Fatalf("create records: %v", err)
	}
	if method != http.MethodPost || path != "/datasheets/d1/records" || body["fieldKey"] != "name" || body["records"] == nil {
		t.Fatalf("request = %s %s body=%v", method, path, body)
	}
	if len(out.(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = aitableExecute(executor, "aitable_ai.delete_records", map[string]any{"datasheetId": "d1", "recordIds": []any{"r1", "r2"}}, aitableTestCredentials)
	if err != nil {
		t.Fatalf("delete records: %v", err)
	}
	if method != http.MethodDelete || query.Get("recordIds") != "r1,r2" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("request = %s query=%s out=%#v", method, query.Encode(), out)
	}
}

func TestAitableIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"success":true,"data":{"spaces":[]}}`)
	})
	executor := &aitableExecutor{client: server.Client(), baseURL: server.URL}
	if _, err := executor.QueryIdentity(context.Background(), aitableTestCredentials); err != nil {
		t.Fatalf("identity: %v", err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success":false,"code":401,"message":"bad token"}`)
	})
	executor = &aitableExecutor{client: server.Client(), baseURL: server.URL}
	_, err := executor.QueryIdentity(context.Background(), aitableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestAitableInvalidInput(t *testing.T) {
	t.Parallel()
	executor := aitableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"aitable_ai.list_nodes", map[string]any{}},
		{"aitable_ai.list_fields", map[string]any{}},
		{"aitable_ai.list_views", map[string]any{"datasheetId": ""}},
		{"aitable_ai.list_records", map[string]any{"datasheetId": "d", "pageSize": 0}},
		{"aitable_ai.list_records", map[string]any{"datasheetId": "d", "pageSize": 1001}},
		{"aitable_ai.list_records", map[string]any{"datasheetId": "d", "pageNum": -1}},
		{"aitable_ai.create_records", map[string]any{"datasheetId": "d", "records": []any{}}},
		{"aitable_ai.update_records", map[string]any{"datasheetId": "d", "records": []any{map[string]any{"fields": map[string]any{}}}}},
		{"aitable_ai.delete_records", map[string]any{"datasheetId": "d", "recordIds": []any{"a,b"}}},
	} {
		_, err := aitableExecute(executor, test.action, test.input, aitableTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := aitableExecute(executor, "aitable_ai.unknown", nil, aitableTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAitableUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"success":false,"message":"aitable says no"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := &aitableExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status   int
		response string
		code     string
	}{
		{http.StatusUnauthorized, `{"success":false,"message":"no"}`, "provider_error"},
		{http.StatusBadRequest, `{"success":false,"message":"no"}`, "provider_error"},
		{http.StatusTooManyRequests, `{"success":false,"message":"slow"}`, "rate_limited"},
		{http.StatusInternalServerError, `{"success":false,"message":"no"}`, "provider_error"},
		{http.StatusOK, `{"success":false,"message":"no"}`, "provider_error"},
		{http.StatusOK, `{"success":false,"code":429,"message":"slow"}`, "rate_limited"},
	} {
		status, response = test.status, test.response
		_, err := aitableExecute(executor, "aitable_ai.list_spaces", map[string]any{}, aitableTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAitableCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := aitableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := aitableExecute(executor, "aitable_ai.list_spaces", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAitableInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"invalid json":  `not json`,
		"not envelope":  `[]`,
		"missing data":  `{"success":true}`,
		"spaces object": `{"success":true,"data":{"spaces":{}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := aitableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			_, err := aitableExecute(executor, "aitable_ai.list_spaces", map[string]any{}, aitableTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
