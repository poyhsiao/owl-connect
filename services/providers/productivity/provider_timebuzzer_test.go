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

const timebuzzerTestCredentials = `{"apiKey":"timebuzzer-secret"}`

func newTimebuzzerTestExecutor(t *testing.T, handler http.HandlerFunc) *timebuzzerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTimebuzzerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTimebuzzerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		wantArray  bool
	}{
		{action: "timebuzzer.get_current_user", wantPath: "/account/me"},
		{action: "timebuzzer.list_layers", wantPath: "/layers", wantArray: true},
		{action: "timebuzzer.list_tiles", input: map[string]any{"archived": "true"}, wantPath: "/tiles", wantQuery: map[string]string{"archived": "true"}, wantArray: true},
		{action: "timebuzzer.list_activities", input: map[string]any{"count": float64(5), "embedTiles": true}, wantPath: "/activities", wantQuery: map[string]string{"count": "5", "embed": "tile"}},
		{action: "timebuzzer.get_activity", input: map[string]any{"activityId": float64(3)}, wantPath: "/activities/3"},
		{action: "timebuzzer.create_activity", input: map[string]any{"startDate": "2026-01-01", "note": "work"}, wantMethod: http.MethodPost, wantPath: "/activities", wantBody: map[string]any{"note": "work"}},
		{action: "timebuzzer.update_activity", input: map[string]any{"activityId": float64(3), "note": "done"}, wantMethod: http.MethodPut, wantPath: "/activities/3", wantBody: map[string]any{"note": "done"}},
		{action: "timebuzzer.delete_activity", input: map[string]any{"activityId": float64(3)}, wantMethod: http.MethodDelete, wantPath: "/activities/3"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTimebuzzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "APIKey timebuzzer-secret" {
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
				if tc.wantArray {
					_, _ = w.Write([]byte(`[{"id":1}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: timebuzzerTestCredentials, Input: tc.input,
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

func TestTimebuzzerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTimebuzzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"timebuzzer-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timebuzzer.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timebuzzer.get_activity", Credentials: timebuzzerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timebuzzer.get_current_user", Credentials: timebuzzerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "timebuzzer-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timebuzzer.unknown", Credentials: timebuzzerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
