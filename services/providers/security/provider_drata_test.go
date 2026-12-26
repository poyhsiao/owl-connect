package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const drataCredentials = `{"apiKey":"drata-secret","region":"eu"}`

func newDrataTestExecutor(t *testing.T, handler http.HandlerFunc) *DrataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DrataExecutor{
		Client: server.Client(),
		BaseURLs: map[string]string{
			"us": server.URL + "/us", "eu": server.URL + "/eu", "apac": server.URL + "/apac",
		},
	}
}

func TestDrataActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "get company", action: "drata.get_company",
			method: http.MethodGet, path: "/eu/company",
			payload: `{"accountId":"a1","name":"Acme"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["company"].(map[string]any)["name"] != "Acme" {
					t.Fatalf("company = %#v", out["company"])
				}
			},
		},
		{
			name: "list workspaces", action: "drata.list_workspaces",
			input:  map[string]any{"cursor": "c1", "size": 10, "sort": "name", "sortDir": "asc", "includeTotalCount": true, "expand": []any{"plans"}},
			method: http.MethodGet, path: "/eu/workspaces",
			query:   "cursor=c1&expand%5B%5D=plans&includeTotalCount=true&size=10&sort=name&sortDir=asc",
			payload: `{"data":[{"id":1}],"pagination":{"totalCount":1}}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["data"].([]any)) != 1 {
					t.Fatalf("data = %#v", out["data"])
				}
			},
		},
		{
			name: "list personnel", action: "drata.list_personnel",
			input:  map[string]any{"employmentStatus": []any{"Active"}, "complianceStatus": []any{"Compliant"}},
			method: http.MethodGet, path: "/eu/personnel",
			query:   "complianceStatus%5B%5D=Compliant&employmentStatus%5B%5D=Active",
			payload: `{"data":[{"id":7}]}`,
			check: func(t *testing.T, out map[string]any) {
				if out["data"].([]any)[0].(map[string]any)["id"] != float64(7) {
					t.Fatalf("data = %#v", out["data"])
				}
			},
		},
		{
			name: "get personnel", action: "drata.get_personnel", input: map[string]any{"personnelId": "p/1"},
			method: http.MethodGet, path: "/eu/personnel/p%2F1",
			payload: `{"id":"p/1"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["personnel"].(map[string]any)["id"] != "p/1" {
					t.Fatalf("personnel = %#v", out["personnel"])
				}
			},
		},
		{
			name: "list controls", action: "drata.list_controls",
			input:  map[string]any{"workspaceId": 5, "isMonitored": true, "ticketStatus": "open", "policyId": 9, "size": 20},
			method: http.MethodGet, path: "/eu/workspaces/5/controls",
			query:   "isMonitored=true&policyId=9&size=20&ticketStatus=open",
			payload: `{"data":[{"id":10}]}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["data"].([]any)) != 1 {
					t.Fatalf("data = %#v", out["data"])
				}
			},
		},
		{
			name: "get control", action: "drata.get_control", input: map[string]any{"workspaceId": 5, "controlId": "c/1", "cursor": "x"},
			method: http.MethodGet, path: "/eu/workspaces/5/controls/c%2F1", query: "cursor=x",
			payload: `{"id":"c/1"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["control"].(map[string]any)["id"] != "c/1" {
					t.Fatalf("control = %#v", out["control"])
				}
			},
		},
		{
			name: "list vendors", action: "drata.list_vendors", input: map[string]any{"risk": "high", "status": "active"},
			method: http.MethodGet, path: "/eu/vendors", query: "risk=high&status=active",
			payload: `{"data":[{"id":3}]}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["data"].([]any)) != 1 {
					t.Fatalf("data = %#v", out["data"])
				}
			},
		},
		{
			name: "get vendor", action: "drata.get_vendor", input: map[string]any{"vendorId": 3},
			method: http.MethodGet, path: "/eu/vendors/3", payload: `{"id":3}`,
			check: func(t *testing.T, out map[string]any) {
				if out["vendor"].(map[string]any)["id"] != float64(3) {
					t.Fatalf("vendor = %#v", out["vendor"])
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDrataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer drata-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: drataCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDrataValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDrataTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow drata-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"drata.get_personnel", nil},
		{"drata.list_controls", nil},
		{"drata.get_control", map[string]any{"workspaceId": 5}},
		{"drata.get_vendor", map[string]any{"vendorId": "bad"}},
		{"drata.list_workspaces", map[string]any{"size": "10"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: drataCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`, `{"apiKey":"k","region":"zz"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "drata.get_company", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "drata.get_company", Credentials: drataCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "drata-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad drata-secret"}`))
	})
	errorExecutor := &DrataExecutor{Client: errorServer.Client(), BaseURLs: map[string]string{"us": errorServer.URL}}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "drata.get_company", Credentials: `{"apiKey":"drata-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "drata-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "drata.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
