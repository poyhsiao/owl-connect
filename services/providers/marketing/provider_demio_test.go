package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const demioTestCredentials = `{"apiKey":"demio-key","apiSecret":"demio-secret"}`

func newDemioTestExecutor(t *testing.T, handler http.HandlerFunc) *demioExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDemioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDemioActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             bool
	}{
		{"demio.list_events", http.MethodGet, "/events", map[string]any{"type": "upcoming"}, map[string]string{"type": "upcoming"}, false},
		{"demio.get_event", http.MethodGet, "/event/12", map[string]any{"id": float64(12), "active": true}, map[string]string{"active": "true"}, false},
		{"demio.get_event_session", http.MethodGet, "/event/12/date/34", map[string]any{"id": float64(12), "date_id": float64(34)}, nil, false},
		{"demio.register_attendee", http.MethodPut, "/event/register", map[string]any{"id": float64(12), "name": " Ada ", "email": "ada@example.com"}, nil, true},
		{"demio.list_event_participants", http.MethodGet, "/report/34/participants", map[string]any{"date_id": float64(34), "status": "attended"}, map[string]string{"status": "attended"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey, gotSecret string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDemioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey, gotSecret, gotQuery = r.Method, r.URL.Path, r.Header.Get("Api-Key"), r.Header.Get("Api-Secret"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: demioTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "demio-key" || gotSecret != "demio-secret" {
				t.Errorf("request = %s %s key=%q secret=%q", gotMethod, gotPath, gotKey, gotSecret)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody && gotBody["name"] != "Ada" {
				t.Errorf("body = %#v", gotBody)
			}
			if out.(map[string]any)["ok"] != true {
				t.Errorf("payload = %#v", out)
			}
		})
	}
}

func TestDemioValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDemioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid demio-key demio-secret"}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"demio.get_event", map[string]any{}},
		{"demio.get_event_session", map[string]any{"id": float64(1)}},
		{"demio.list_event_participants", map[string]any{}},
		{"demio.register_attendee", map[string]any{"name": "Ada", "email": "a@b.c"}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: demioTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demio.list_events", Credentials: `{"apiKey":"demio-key"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demio.unknown", Credentials: demioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demio.list_events", Credentials: demioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "demio-key") || strings.Contains(err.Error(), "demio-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redaction: %v", err)
	}
}
