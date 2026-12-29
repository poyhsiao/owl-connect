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

const refinerTestCredentials = `{"apiKey":"refiner-secret"}`

func newRefinerTestExecutor(t *testing.T, handler http.HandlerFunc) *refinerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRefinerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRefinerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "refiner.get_account_info", wantPath: "/account"},
		{action: "refiner.list_contacts", input: map[string]any{"page": float64(2), "pageCursor": "c1"}, wantPath: "/contacts", wantQuery: map[string]string{"page": "2", "page_cursor": "c1"}},
		{action: "refiner.get_contact", input: map[string]any{"email": "ada@example.com"}, wantPath: "/contact", wantQuery: map[string]string{"email": "ada@example.com"}},
		{action: "refiner.identify_user", input: map[string]any{"email": "ada@example.com", "traits": map[string]any{"plan": "pro"}}, wantMethod: http.MethodPost, wantPath: "/identify-user", wantBody: map[string]any{"email": "ada@example.com", "plan": "pro"}},
		{action: "refiner.track_event", input: map[string]any{"eventName": "signup", "eventAttributes": map[string]any{"source": "web"}}, wantMethod: http.MethodPost, wantPath: "/track-event", wantBody: map[string]any{"event_name": "signup", "source": "web"}},
		{action: "refiner.list_forms", input: map[string]any{"showInfo": true}, wantPath: "/forms", wantQuery: map[string]string{"show_info": "true"}},
		{action: "refiner.list_segments", input: map[string]any{"uuid": "s1"}, wantPath: "/segments", wantQuery: map[string]string{"uuid": "s1"}},
		{action: "refiner.list_responses", input: map[string]any{"currentPage": float64(3)}, wantPath: "/responses", wantQuery: map[string]string{"current_page": "3"}},
		{action: "refiner.tag_response", input: map[string]any{"responseUuid": "r1", "tagName": "vip"}, wantMethod: http.MethodPost, wantPath: "/responses/tags", wantBody: map[string]any{"response_uuid": "r1", "tag_name": "vip"}},
		{action: "refiner.get_reporting", input: map[string]any{"reportType": "summary", "questionIdentifiers": []any{"q1", "q2"}}, wantPath: "/reporting", wantQuery: map[string]string{"report_type": "summary"}},
		{action: "refiner.add_contact_to_segment", input: map[string]any{"segmentUuid": "s1", "email": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/sync-segment", wantBody: map[string]any{"segment_uuid": "s1", "email": "ada@example.com"}},
		{action: "refiner.remove_contact_from_segment", input: map[string]any{"segmentUuid": "s1", "uuid": "u1"}, wantMethod: http.MethodDelete, wantPath: "/sync-segment", wantBody: map[string]any{"segment_uuid": "s1", "uuid": "u1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRefinerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer refiner-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "refiner.get_reporting" {
					if got := r.URL.Query()["question_identifiers[]"]; len(got) != 2 {
						t.Errorf("question_identifiers[] = %v", got)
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
				_, _ = w.Write([]byte(`{"items":[],"pagination":{},"message":"ok"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: refinerTestCredentials, Input: tc.input,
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

func TestRefinerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRefinerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"refiner-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "refiner.get_account_info", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "refiner.get_contact", Credentials: refinerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "refiner.track_event", Credentials: refinerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "refiner.get_account_info", Credentials: refinerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "refiner-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "refiner.unknown", Credentials: refinerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
