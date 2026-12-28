package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tendataTestCredentials = `{"apiKey":"tendata-secret"}`

func newTendataTestExecutor(t *testing.T, handler http.HandlerFunc) *tendataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTendataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTendataActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "tendata.get_account", wantPath: "/account"},
		{action: "tendata.list_companies", input: map[string]any{"keyword": "acme"}, wantPath: "/company/list", wantQuery: map[string]string{"pageNo": "1", "pageSize": "20"}},
		{action: "tendata.get_contact_social_links", input: map[string]any{"mailsouId": "c1"}, wantPath: "/contact/c1/social"},
		{action: "tendata.list_charge_records", wantMethod: http.MethodPost, wantPath: "/billing/charges/query", wantBody: map[string]any{"limit": float64(100)}},
		{
			action:     "tendata.analyze_destinations",
			input:      map[string]any{"startDate": "2025-01-01", "endDate": "2025-06-01", "hsCode": "1234", "weight": []any{"10", "20"}},
			wantMethod: http.MethodPost, wantPath: "/trade/country-of-destination-code",
			wantBody: map[string]any{"hsCode": "1234", "startDate": "2025-01-01", "endDate": "2025-06-01", "pageNo": float64(1), "pageSize": float64(10)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTendataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/access-token" {
					if got := r.URL.Query().Get("apiKey"); got != "tendata-secret" {
						t.Errorf("token apiKey = %q", got)
					}
					_, _ = w.Write([]byte(`{"success":true,"data":{"accessToken":"access-token-1","expiresIn":3600,"unit":"SECONDS","tokenType":"Bearer"}}`))
					return
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer access-token-1" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"success":true,"data":{"ok":true}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tendataTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok || object["success"] != true {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestTendataValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTendataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/access-token" {
			_, _ = w.Write([]byte(`{"success":false,"code":"40101","msg":"tendata-secret rejected"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tendata.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tendata.get_account", Credentials: tendataTestCredentials})
	if err == nil || !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tendata-secret") {
		t.Fatalf("expected redacted rate limit error, got: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tendata.analyze_hs_codes", Credentials: tendataTestCredentials, Input: map[string]any{"startDate": "2025-01-01", "endDate": "2025-01-01"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tendata.unknown", Credentials: tendataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
