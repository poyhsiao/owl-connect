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

const quickbaseTestCredentials = `{"apiKey":"quickbase-secret","realmHostname":"acme.quickbase.com"}`

func newQuickbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *quickbaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuickbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuickbaseActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "quickbase.get_app", input: map[string]any{"appId": "babc"}, wantPath: "/apps/babc"},
		{action: "quickbase.list_app_tables", input: map[string]any{"appId": "babc"}, wantPath: "/tables"},
		{action: "quickbase.get_table_fields", input: map[string]any{"tableId": "btab", "includeFieldPerms": true}, wantPath: "/fields"},
		{action: "quickbase.query_records", input: map[string]any{"tableId": "btab", "where": "{3.GT.0}"}, wantMethod: http.MethodPost, wantPath: "/records/query", wantBody: map[string]any{"from": "btab"}},
		{action: "quickbase.upsert_records", input: map[string]any{"tableId": "btab", "data": []any{map[string]any{"3": "x"}}, "mergeFieldId": 3}, wantMethod: http.MethodPost, wantPath: "/records", wantBody: map[string]any{"to": "btab"}},
		{action: "quickbase.delete_records", input: map[string]any{"tableId": "btab", "recordIds": []any{"1", "2"}}, wantMethod: http.MethodDelete, wantPath: "/records"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQuickbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "QB-USER-TOKEN quickbase-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("QB-Realm-Hostname"); got != "acme.quickbase.com" {
					t.Errorf("realm = %q", got)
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
				switch tc.action {
				case "quickbase.get_app":
					_, _ = w.Write([]byte(`{"id":"babc","name":"App"}`))
				case "quickbase.list_app_tables", "quickbase.get_table_fields":
					_, _ = w.Write([]byte(`[{"id":"btab","name":"Table"}]`))
				case "quickbase.delete_records":
					if got := r.URL.Query().Get("where") + ""; got != "" {
						t.Errorf("unexpected query: %s", got)
					}
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					if body["where"] != "{3.EX.1}OR{3.EX.2}" {
						t.Errorf("where = %v", body["where"])
					}
					_, _ = w.Write([]byte(`{"numberDeleted":2}`))
				case "quickbase.query_records":
					_, _ = w.Write([]byte(`{"data":[],"fields":[],"metadata":{}}`))
				default:
					_, _ = w.Write([]byte(`{"data":[],"metadata":{}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quickbaseTestCredentials, Input: tc.input,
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

func TestQuickbaseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuickbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"quickbase-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.get_app", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.get_app", Credentials: `{"apiKey":"quickbase-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.get_app", Credentials: `{"apiKey":"quickbase-secret","realmHostname":"evil.example.com"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.upsert_records", Credentials: quickbaseTestCredentials, Input: map[string]any{"tableId": "btab", "mergeFieldId": 3, "mergeFieldName": "id", "data": []any{}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.get_app", Credentials: quickbaseTestCredentials, Input: map[string]any{"appId": "babc"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quickbase-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.unknown", Credentials: quickbaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuickbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbase.get_app", Credentials: quickbaseTestCredentials, Input: map[string]any{"appId": "babc"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
