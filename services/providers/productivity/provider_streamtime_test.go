package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const streamtimeTestCredentials = `{"apiKey":"time-secret"}`

func newStreamtimeTestExecutor(t *testing.T, handler http.HandlerFunc) *streamtimeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStreamtimeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStreamtimeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		wantArray  bool
		wantKey    string
	}{
		{action: "streamtime.get_organisation", wantMethod: http.MethodGet, wantPath: "/organisation", wantKey: "organisation"},
		{action: "streamtime.list_branches", wantMethod: http.MethodGet, wantPath: "/branches", wantArray: true, wantKey: "branches"},
		{action: "streamtime.list_rate_cards", wantMethod: http.MethodGet, wantPath: "/rate_cards", wantArray: true, wantKey: "rateCards"},
		{action: "streamtime.list_users", wantMethod: http.MethodGet, wantPath: "/users", wantArray: true, wantKey: "users"},
		{action: "streamtime.create_company", input: map[string]any{"name": "Acme", "phone1": "123"}, wantMethod: http.MethodPost, wantPath: "/companies", wantBody: map[string]any{"name": "Acme", "phone1": "123"}, wantKey: "company"},
		{action: "streamtime.get_company", input: map[string]any{"companyId": 7}, wantMethod: http.MethodGet, wantPath: "/companies/7", wantKey: "company"},
		{action: "streamtime.update_company", input: map[string]any{"companyId": 7, "name": "Acme 2"}, wantMethod: http.MethodPut, wantPath: "/companies/7", wantBody: map[string]any{"name": "Acme 2"}, wantKey: "company"},
		{action: "streamtime.list_company_contacts", input: map[string]any{"companyId": 7}, wantMethod: http.MethodGet, wantPath: "/companies/7/contacts", wantArray: true, wantKey: "contacts"},
		{action: "streamtime.create_company_contact", input: map[string]any{"companyId": 7, "firstName": "Ada", "email": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/companies/7/contacts", wantBody: map[string]any{"firstName": "Ada", "email": "ada@example.com"}, wantKey: "contact"},
		{action: "streamtime.get_contact", input: map[string]any{"contactId": 3}, wantMethod: http.MethodGet, wantPath: "/contacts/3", wantKey: "contact"},
		{action: "streamtime.update_contact", input: map[string]any{"contactId": 3, "position": "CTO"}, wantMethod: http.MethodPut, wantPath: "/contacts/3", wantBody: map[string]any{"position": "CTO"}, wantKey: "contact"},
		{action: "streamtime.create_job", input: map[string]any{"companyId": 7, "name": "Launch", "branchId": 2}, wantMethod: http.MethodPost, wantPath: "/jobs", wantBody: map[string]any{"companyId": float64(7), "name": "Launch", "branchId": float64(2)}, wantKey: "job"},
		{action: "streamtime.get_job", input: map[string]any{"jobId": 9}, wantMethod: http.MethodGet, wantPath: "/jobs/9", wantKey: "job"},
		{action: "streamtime.update_job", input: map[string]any{"jobId": 9, "name": "Launch 2"}, wantMethod: http.MethodPut, wantPath: "/jobs/9", wantBody: map[string]any{"name": "Launch 2"}, wantKey: "job"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStreamtimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer time-secret" {
					t.Errorf("Authorization = %q", got)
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
					if _, ok := body["companyId"]; tc.wantPath == "/companies/7" && ok {
						t.Errorf("body must omit companyId")
					}
				}
				if tc.wantArray {
					_, _ = w.Write([]byte(`[{"id":1}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1,"name":"Acme"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: streamtimeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantArray {
				items, ok := record[tc.wantKey].([]any)
				if !ok || len(items) != 1 {
					t.Fatalf("output[%s] = %v", tc.wantKey, record[tc.wantKey])
				}
			} else if obj, ok := record[tc.wantKey].(map[string]any); !ok || obj["id"] == nil {
				t.Fatalf("output[%s] = %v", tc.wantKey, record[tc.wantKey])
			}
		})
	}
}

func TestStreamtimeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStreamtimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"time-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamtime.get_organisation", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamtime.get_company", Credentials: streamtimeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamtime.get_organisation", Credentials: streamtimeTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "time-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamtime.unknown", Credentials: streamtimeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStreamtimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamtime.get_organisation", Credentials: streamtimeTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
