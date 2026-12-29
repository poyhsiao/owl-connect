package geo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const postgridVerifyTestCredentials = `{"apiKey":"verify-secret"}`

func newPostgridVerifyTestExecutor(t *testing.T, handler http.HandlerFunc) *postgridVerifyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPostgridVerifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPostgridVerifyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		body   string
	}{
		{"postgrid_verify.verify_address", map[string]any{"line1": "123 Main", "postalOrZip": "10001", "includeDetails": true, "geocode": false}, "/verifications", "geocode=false&includeDetails=true", `{"status":"valid"}`},
		{"postgrid_verify.autocomplete_address", map[string]any{"partialStreet": "123 Mai", "cityFilter": "New York"}, "/completions", "", `{"status":"ok"}`},
		{"postgrid_verify.parse_address", map[string]any{"address": "123 Main St, New York, NY 10001"}, "/parses", "", `{"status":"ok"}`},
		{"postgrid_verify.lookup_city_state_from_postal", map[string]any{"postalOrZip": "10001"}, "/zip_codes", "", `{"status":"ok"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query, auth, body string
			executor := newPostgridVerifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				path, query, auth, body = r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key"), string(raw)
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				_, _ = io.WriteString(w, tc.body)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: postgridVerifyTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || query != tc.query || auth != "verify-secret" || out == nil {
				t.Fatalf("path=%q query=%q auth=%q out=%#v", path, query, auth, out)
			}
			var payload map[string]any
			_ = json.Unmarshal([]byte(body), &payload)
			if len(payload) == 0 {
				t.Fatalf("empty body")
			}
		})
	}
}

func TestPostgridVerifyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPostgridVerifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"verify-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"postgrid_verify.autocomplete_address", map[string]any{}},
		{"postgrid_verify.parse_address", map[string]any{}},
		{"postgrid_verify.lookup_city_state_from_postal", map[string]any{}},
		{"postgrid_verify.verify_address", map[string]any{"includeDetails": "yes"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: postgridVerifyTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid_verify.unknown", Credentials: postgridVerifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "postgrid_verify.parse_address", Input: map[string]any{"address": "123 Main"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid_verify.parse_address", Input: map[string]any{"address": "123 Main"}, Credentials: postgridVerifyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "verify-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPostgridVerifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid_verify.parse_address", Input: map[string]any{"address": "123 Main"}, Credentials: postgridVerifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
