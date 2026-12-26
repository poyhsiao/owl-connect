package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const solarwindsTestCredentials = `{"apiKey":"solarwinds-secret","region":"us"}`

func newSolarwindsTestExecutor(t *testing.T, handler http.HandlerFunc) *solarwindsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSolarwindsServiceDeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSolarwindsServiceDeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		response   string
	}{
		{action: "solarwinds_service_desk.list_incidents", input: map[string]any{"page": 2},
			wantPath: "/incidents.json", wantKey: "incidents", response: `[{"id":1}]`},
		{action: "solarwinds_service_desk.get_incident", input: map[string]any{"id": "1"},
			wantPath: "/incidents/1.json", wantKey: "incident", response: `{"id":1}`},
		{action: "solarwinds_service_desk.create_incident", input: map[string]any{"incident": map[string]any{"name": " outage "}},
			wantMethod: http.MethodPost, wantPath: "/incidents.json", wantKey: "incident", response: `{"id":2}`},
		{action: "solarwinds_service_desk.update_incident", input: map[string]any{"id": "2", "incident": map[string]any{"state": "closed"}},
			wantMethod: http.MethodPut, wantPath: "/incidents/2.json", wantKey: "incident", response: `{"id":2}`},
		{action: "solarwinds_service_desk.delete_incident", input: map[string]any{"id": "2"},
			wantMethod: http.MethodDelete, wantPath: "/incidents/2.json", wantKey: "deleted_ids", response: `{"deleted_ids":[2]}`},
		{action: "solarwinds_service_desk.create_incident_comment", input: map[string]any{"id": "2", "body": "note"},
			wantMethod: http.MethodPost, wantPath: "/incidents/2/comments.json", wantKey: "comment",
			response: `{"comment":{"id":3,"body":"note"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSolarwindsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("X-Samanage-Authorization"); got != "Bearer solarwinds-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "solarwinds_service_desk.list_incidents" {
					w.Header().Set("x-total-count", "7")
					w.Header().Set("x-per-page", "10")
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: solarwindsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSolarwindsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSolarwindsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid solarwinds-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solarwinds_service_desk.list_incidents", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = NewSolarwindsServiceDeskExecutor().Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "solarwinds_service_desk.list_incidents", Credentials: `{"apiKey":"k","region":"mars"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solarwinds_service_desk.get_incident", Credentials: solarwindsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solarwinds_service_desk.unknown", Credentials: solarwindsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solarwinds_service_desk.list_incidents", Credentials: solarwindsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "solarwinds-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSolarwindsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "solarwinds_service_desk.list_incidents", Credentials: solarwindsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
