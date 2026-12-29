package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shortenRestTestCredentials = `{"apiKey":"shortenrest-secret"}`

func newShortenRestTestExecutor(t *testing.T, handler http.HandlerFunc) *shortenRestExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShortenRestExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShortenRestActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
	}{
		{"shorten_rest.create_alias", map[string]any{"domainName": "s.id", "aliasName": "a", "destinations": []any{map[string]any{"url": "https://example.com"}}}, http.MethodPost, "/aliases", `{"aliasName":"a","domainName":"s.id","shortUrl":"https://s.id/a"}`},
		{"shorten_rest.get_alias", map[string]any{"domainName": "s.id", "aliasName": "a"}, http.MethodGet, "/aliases", `{"name":"a","domainName":"s.id"}`},
		{"shorten_rest.update_alias", map[string]any{"domainName": "s.id", "aliasName": "a"}, http.MethodPut, "/aliases", ``},
		{"shorten_rest.delete_alias", map[string]any{"domainName": "s.id", "aliasName": "a"}, http.MethodDelete, "/aliases", ``},
		{"shorten_rest.list_aliases", map[string]any{"limit": 5}, http.MethodGet, "/aliases/all", `{"aliases":["a"],"lastId":"a"}`},
		{"shorten_rest.list_clicks", map[string]any{"limit": 2}, http.MethodGet, "/clicks", `{"clicks":[{"country":"US"}],"lastId":"c1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShortenRestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "shortenrest-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.action == "shorten_rest.create_alias" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["destinations"] == nil {
						t.Errorf("missing destinations in body")
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shortenRestTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestShortenRestValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShortenRestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shortenrest-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shorten_rest.list_aliases", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shorten_rest.list_aliases", Credentials: shortenRestTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shortenrest-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shorten_rest.unknown", Credentials: shortenRestTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShortenRestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shorten_rest.list_aliases", Credentials: shortenRestTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
