package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const detrackTestCredentials = `{"apiKey":"dt-secret"}`

func newDetrackTestExecutor(t *testing.T, handler http.HandlerFunc) *detrackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &detrackExecutor{client: server.Client(), baseURL: server.URL + "/api/v2"}
}

func TestDetrackActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     string
		input      map[string]any
		method     string
		path       string
		wantQuery  string
		wantBody   string
		response   string
		wantStatus int
	}{
		{
			name:      "list_jobs",
			action:    "detrack.list_jobs",
			input:     map[string]any{"limit": 5, "status": "delivered"},
			method:    http.MethodGet,
			path:      "/api/v2/dn/jobs",
			wantQuery: "limit=5&status=delivered",
			response:  `{"data":[{"do_number":"DO-1"}],"links":{},"total_count":1}`,
		},
		{
			name:     "create_job",
			action:   "detrack.create_job",
			input:    map[string]any{"doNumber": "DO-1", "date": "2026-01-01", "address": "Main St", "items": []any{map[string]any{"sku": "A"}}},
			method:   http.MethodPost,
			path:     "/api/v2/dn/jobs",
			wantBody: `"address":"Main St"`,
			response: `{"data":{"do_number":"DO-1"}}`,
		},
		{
			name:     "get_job",
			action:   "detrack.get_job",
			input:    map[string]any{"doNumber": "DO/1", "date": "2026-01-01"},
			method:   http.MethodGet,
			path:     "/api/v2/dn/jobs/DO%2F1/2026-01-01",
			response: `{"data":{"do_number":"DO/1"}}`,
		},
		{
			name:     "update_job",
			action:   "detrack.update_job",
			input:    map[string]any{"doNumber": "DO-1", "date": "2026-01-01", "instructions": "leave at door"},
			method:   http.MethodPut,
			path:     "/api/v2/dn/jobs/DO-1/2026-01-01",
			wantBody: `"instructions":"leave at door"`,
			response: `{"data":{"do_number":"DO-1"}}`,
		},
		{
			name:     "delete_job",
			action:   "detrack.delete_job",
			input:    map[string]any{"doNumber": "DO-1", "date": "2026-01-01"},
			method:   http.MethodDelete,
			path:     "/api/v2/dn/jobs/DO-1/2026-01-01",
			response: `{}`,
		},
		{
			name:     "search_jobs",
			action:   "detrack.search_jobs",
			input:    map[string]any{"jobType": "Delivery", "dateFrom": "2026-01-01"},
			method:   http.MethodPost,
			path:     "/api/v2/dn/jobs/search",
			wantBody: `"job_type":"Delivery"`,
			response: `{"data":[],"links":{}}`,
		},
		{
			name:      "list_depots",
			action:    "detrack.list_depots",
			input:     map[string]any{"page": 1},
			method:    http.MethodGet,
			path:      "/api/v2/dn/depots",
			wantQuery: "page=1",
			response:  `{"data":[],"links":{},"total_count":0}`,
		},
		{
			name:       "missing address",
			action:     "detrack.create_job",
			input:      map[string]any{"doNumber": "DO-1", "date": "2026-01-01"},
			wantStatus: 422,
		},
		{
			name:       "empty update",
			action:     "detrack.update_job",
			input:      map[string]any{"doNumber": "DO-1", "date": "2026-01-01"},
			wantStatus: 422,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDetrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if test.path != "" && (r.Method != test.method || r.URL.EscapedPath() != test.path) {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if got := r.Header.Get("X-API-KEY"); got != "dt-secret" {
					t.Errorf("X-API-KEY = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: detrackTestCredentials,
				Input:       test.input,
			})
			if test.wantStatus != 0 {
				providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, test.wantStatus)
				return
			}
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.action == "detrack.delete_job" && out.(map[string]any)["deleted"] != true {
				t.Errorf("output = %#v", out)
			}
		})
	}
}

func TestDetrackCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDetrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"invalid dt-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "detrack.list_jobs",
		Credentials: detrackTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "dt-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "detrack.list_jobs", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
