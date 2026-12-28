package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tldvTestCredentials = `{"apiKey":"tldv-secret"}`

func newTldvTestExecutor(t *testing.T, handler http.HandlerFunc) *tldvExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTldvExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTldvActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
	}{
		{action: "tldv.list_meetings", input: map[string]any{"limit": float64(5), "query": "standup"}, wantPath: "/meetings", wantQuery: map[string]string{"limit": "5", "query": "standup"}},
		{action: "tldv.get_meeting", input: map[string]any{"meetingId": "m1"}, wantPath: "/meetings/m1"},
		{action: "tldv.get_transcript", input: map[string]any{"meetingId": "m1"}, wantPath: "/meetings/m1/transcript"},
		{action: "tldv.get_notes", input: map[string]any{"meetingId": "m1"}, wantPath: "/meetings/m1/notes"},
		{action: "tldv.import_meeting", input: map[string]any{"name": "Demo", "url": "https://example.com/rec"}, wantMethod: http.MethodPost, wantPath: "/meetings/import"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTldvTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "tldv-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"id":"m1","meetings":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tldvTestCredentials, Input: tc.input,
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

func TestTldvValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTldvTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tldv-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tldv.list_meetings", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tldv.get_meeting", Credentials: tldvTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tldv.list_meetings", Credentials: tldvTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tldv-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tldv.unknown", Credentials: tldvTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
