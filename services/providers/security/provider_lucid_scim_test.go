package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lucidScimTestExecutor(t *testing.T, handler http.HandlerFunc) *lucidScimExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLucidScimExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLucidScimExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := lucidScimTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Accept") != "application/scim+json, application/json" {
			t.Errorf("accept = %q", r.Header.Get("Accept"))
		}
		switch {
		case r.URL.Path == "/ServiceProviderConfig":
			_, _ = io.WriteString(w, `{"documentationUri":"https://lucid.app"}`)
		case r.URL.Path == "/Users" || r.URL.Path == "/Groups":
			_, _ = io.WriteString(w, `{"Resources":[{"id":"1"}],"totalResults":1,"startIndex":1,"itemsPerPage":1,"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"]}`)
		case strings.HasPrefix(r.URL.Path, "/Users/") || strings.HasPrefix(r.URL.Path, "/Groups/"):
			_, _ = io.WriteString(w, `{"id":"1","displayName":"Demo"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"lucid_scim.get_service_provider_config", nil},
		{"lucid_scim.list_users", map[string]any{"startIndex": 1, "count": 10, "filter": `userName eq "a"`, "attributes": []any{"id", "userName"}}},
		{"lucid_scim.get_user", map[string]any{"id": "u 1", "excludedAttributes": []any{"groups"}}},
		{"lucid_scim.list_groups", map[string]any{"count": 10}},
		{"lucid_scim.get_group", map[string]any{"id": "g1"}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /ServiceProviderConfig,GET /Users?attributes=id%2CuserName&count=10&filter=userName+eq+%22a%22&startIndex=1,GET /Users/u%201?excludedAttributes=groups,GET /Groups?count=10,GET /Groups/g1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLucidScimExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lucidScimTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "lucid_scim.get_service_provider_config", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"lucid_scim.get_user", nil, "invalid_input"},
		{"lucid_scim.get_group", map[string]any{"id": ""}, "invalid_input"},
		{"lucid_scim.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lucidScimTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"too many requests secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lucid_scim.get_service_provider_config", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
