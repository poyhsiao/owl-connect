package services

import (
	"context"
	"io"
	"net/http"
	"testing"
)

func ipstackTestExecutor(t *testing.T, handler http.HandlerFunc) *ipstackExecutor {
	t.Helper()

	server := newProviderTestServer(t, handler)
	executor := newIpstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestIpstackExecutorLookupPaths(t *testing.T) {
	t.Parallel()
	paths := make(map[string]string)
	executor := ipstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.URL.Query().Get("access_key") + "|" + r.URL.Query().Get("fields")
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8","country_name":"United States"}`)
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"ipstack.lookup_current_ip", map[string]any{"fields": []any{"ip", "country_name"}}, "/check"},
		{"ipstack.lookup_ip", map[string]any{"ip": "8.8.8.8"}, "/8.8.8.8"},
		{"ipstack.bulk_lookup", map[string]any{"ips": []any{"8.8.8.8", "1.1.1.1"}}, "/8.8.8.8,1.1.1.1"},
	} {
		if _, err := executor.Execute(context.Background(), ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := paths[test.path]; !ok {
			t.Fatalf("%s did not call %s: %#v", test.action, test.path, paths)
		}
	}
	if got := paths["/check"]; got != "secret|ip,country_name" {
		t.Fatalf("check query = %q", got)
	}
}

func TestIpstackExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ipstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipstack.lookup_ip", map[string]any{}},
		{"ipstack.bulk_lookup", map[string]any{}},
		{"ipstack.bulk_lookup", map[string]any{"ips": []any{}}},
		{"ipstack.bulk_lookup", map[string]any{"ips": []any{"8.8.8.8", 1}}},
		{"ipstack.lookup_current_ip", map[string]any{"fields": "ip"}},
	} {
		_, err := executor.Execute(context.Background(), ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		assertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "ipstack.unknown", Credentials: `{"apiKey":"secret"}`})
	assertRuntimeCode(t, err, "action_not_found")
}

func TestIpstackExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		code string
	}{
		{"usage limit", `{"success":false,"error":{"code":104,"type":"usage_limit_reached","info":"quota"}}`, "rate_limited"},
		{"invalid key", `{"success":false,"error":{"code":101,"type":"invalid_access_key","info":"bad key"}}`, "provider_error"},
		{"invalid ip", `{"success":false,"error":{"code":106,"type":"invalid_ip_address","info":"bad ip"}}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ipstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), ExecuteRequest{
				ActionID:    "ipstack.lookup_current_ip",
				Credentials: `{"apiKey":"secret"}`,
			})
			assertRuntimeCode(t, err, test.code)
		})
	}
}

func TestIpstackExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ipstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), ExecuteRequest{
			ActionID:    "ipstack.lookup_current_ip",
			Credentials: credentials,
		})
		assertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
