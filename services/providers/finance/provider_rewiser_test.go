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

const rewiserTestCredentials = `{"apiKey":"rewiser-secret"}`

func newRewiserTestExecutor(t *testing.T, handler http.HandlerFunc) *rewiserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRewiserExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRewiserActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "rewiser.get_folders", wantPath: "/get-folders"},
		{action: "rewiser.get_recent_transactions", input: map[string]any{"folder_mode": "single", "folder_id": "f1", "type": "income"}, wantPath: "/get-recent-transactions", wantQuery: map[string]string{"folder_mode": "single", "folder_id": "f1", "type": "income", "format": "standard"}},
		{action: "rewiser.create_multiple_transactions", input: map[string]any{"transactions": []any{map[string]any{"amount": float64(10)}}}, wantMethod: http.MethodPost, wantPath: "/create_multiple_transactions", wantBody: map[string]any{"transactions": []any{map[string]any{"amount": float64(10)}}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRewiserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer rewiser-secret" {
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
					if len(body["transactions"].([]any)) != 1 {
						t.Errorf("body = %v", body)
					}
				}
				switch tc.action {
				case "rewiser.get_folders":
					_, _ = w.Write([]byte(`[{"id":"f1"}]`))
				case "rewiser.get_recent_transactions":
					_, _ = w.Write([]byte(`{"success":true,"count":1,"data":[{"id":"t1"}]}`))
				default:
					_, _ = w.Write([]byte(`{"success":true,"inserted_count":1,"inserted":[{"id":"t1"}]}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rewiserTestCredentials, Input: tc.input,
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

func TestRewiserValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRewiserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"rewiser-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rewiser.get_folders", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rewiser.get_recent_transactions", Credentials: rewiserTestCredentials, Input: map[string]any{"folder_mode": "single"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rewiser.create_multiple_transactions", Credentials: rewiserTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rewiser.get_folders", Credentials: rewiserTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rewiser-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rewiser.unknown", Credentials: rewiserTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
