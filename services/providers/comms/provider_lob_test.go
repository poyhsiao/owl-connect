package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const lobTestCredentials = `{"apiKey":"secret"}`

func newLobTestExecutor(t *testing.T, handler http.HandlerFunc) *LobExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &LobExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestLobActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   map[string]string
		payload string
		check   func(t *testing.T, body map[string]any, out map[string]any)
	}{
		{
			name:    "verify us address",
			action:  "lob.verify_us_address",
			input:   map[string]any{"primary_line": "185 Berry St", "city": "San Francisco", "state": "CA"},
			method:  http.MethodPost,
			path:    "/us_verifications",
			payload: `{"primary_line":"185 Berry St","deliverability":"deliverable"}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if body["city"] != "San Francisco" {
					t.Errorf("body = %#v", body)
				}
				if out["verification"].(map[string]any)["deliverability"] != "deliverable" {
					t.Errorf("out = %#v", out)
				}
			},
		},
		{
			name:    "bulk verify us addresses",
			action:  "lob.bulk_verify_us_addresses",
			input:   map[string]any{"addresses": []any{map[string]any{"primary_line": "a"}}},
			method:  http.MethodPost,
			path:    "/us_verifications/bulk",
			payload: `{"addresses":[{"primary_line":"a"}],"errors":[]}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if _, ok := body["addresses"].([]any); !ok {
					t.Errorf("body = %#v", body)
				}
				if list := out["verifications"].([]any); len(list) != 1 {
					t.Errorf("verifications = %#v", list)
				}
			},
		},
		{
			name:    "autocomplete us addresses",
			action:  "lob.autocomplete_us_addresses",
			input:   map[string]any{"address_prefix": "185 Berry", "state": "CA", "geo_ip_sort": true},
			method:  http.MethodGet,
			path:    "/us_autocompletions",
			query:   map[string]string{"address_prefix": "185 Berry", "state": "CA", "geo_ip_sort": "true"},
			payload: `{"suggestions":[{"primary_line":"185 Berry St"}]}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if list := out["suggestions"].([]any); len(list) != 1 {
					t.Errorf("suggestions = %#v", list)
				}
			},
		},
		{
			name:    "verify international address",
			action:  "lob.verify_international_address",
			input:   map[string]any{"primary_line": "Rue X", "country": "FR"},
			method:  http.MethodPost,
			path:    "/intl_verifications",
			payload: `{"primary_line":"Rue X","country":"FR"}`,
		},
		{
			name:    "bulk verify international addresses",
			action:  "lob.bulk_verify_international_addresses",
			input:   map[string]any{"addresses": []any{map[string]any{"primary_line": "Rue X", "country": "FR"}}},
			method:  http.MethodPost,
			path:    "/intl_verifications/bulk",
			payload: `{"addresses":[{"primary_line":"Rue X"}]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newLobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &request)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: lobTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.check != nil {
				test.check(t, request, out.(map[string]any))
			}
		})
	}
}

func TestLobInputValidation(t *testing.T) {
	t.Parallel()

	executor := newLobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Lob")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"lob.verify_us_address", map[string]any{}},
		{"lob.verify_international_address", map[string]any{"primary_line": "Rue X"}},
		{"lob.autocomplete_us_addresses", map[string]any{}},
		{"lob.bulk_verify_us_addresses", map[string]any{"addresses": "nope"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: lobTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestLobUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"unprocessable", http.StatusUnprocessableEntity, "provider_error", http.StatusUnprocessableEntity},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newLobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"error":{"message":"upstream failure"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "lob.verify_us_address",
				Credentials: lobTestCredentials,
				Input:       map[string]any{"primary_line": "185 Berry St"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestLobCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newLobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Lob")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "lob.verify_us_address",
			Credentials: credentials,
			Input:       map[string]any{"primary_line": "185 Berry St"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestLobUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newLobTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Lob")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lob.create_postcard",
		Credentials: lobTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
