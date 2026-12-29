package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eagleDocCredentials = `{"apiKey":"eagle-secret"}`

func newEagleDocTestExecutor(t *testing.T, handler http.HandlerFunc) *EagleDocExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &EagleDocExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestEagleDocActions(t *testing.T) {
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
			name: "process finance document", action: "eagle_doc.process_finance_document",
			input:  map[string]any{"contentBase64": "SGVsbG8=", "fileName": "invoice.pdf", "mimeType": "application/pdf", "privacy": true, "fullText": true},
			method: http.MethodPost, path: "/api/finance/v1/processing", query: "fullText=true&privacy=true",
			payload: `{"docType":"INVOICE","general":{"total":{"value":"10.00","confidence":0.9}},"pages":[{"width":100,"height":200}],"fullText":[["line"]]}`,
			check: func(t *testing.T, out map[string]any) {
				if out["docType"] != "INVOICE" {
					t.Fatalf("out = %#v", out)
				}
				general := out["general"].(map[string]any)
				if general["total"].(map[string]any)["value"] != "10.00" {
					t.Fatalf("general = %#v", general)
				}
			},
		},
		{
			name: "get current usage", action: "eagle_doc.get_current_usage",
			method: http.MethodGet, path: "/api/usage/v1/current",
			payload: `{"currentMonth":"2026-12","contractQuota":100,"quotaUsed":10,"overUsageAllowed":false,"overUsage":0,"pricePerPageOverUsage":0.5,"overUsageCost":0}`,
			check: func(t *testing.T, out map[string]any) {
				if out["currentMonth"] != "2026-12" || out["contractQuota"] != 100 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list monthly usage", action: "eagle_doc.list_monthly_usage",
			method: http.MethodGet, path: "/api/usage/v1/monthly",
			payload: `[{"quotaUsed":10,"quotaDate":"2026-12","additionalInfo":{}}]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["months"].([]any)) != 1 {
					t.Fatalf("months = %#v", out["months"])
				}
			},
		},
		{
			name: "list usage logs", action: "eagle_doc.list_usage_logs",
			method: http.MethodGet, path: "/api/usage/v1/logs",
			payload: `[{"pages":2,"time":"2026-12-01","timeRequested":"2026-12-01"}]`,
			check: func(t *testing.T, out map[string]any) {
				if out["logs"].([]any)[0].(map[string]any)["pages"] != 2 {
					t.Fatalf("logs = %#v", out["logs"])
				}
			},
		},
		{
			name: "get quota", action: "eagle_doc.get_quota",
			method: http.MethodGet, path: "/api/management/v1/quota",
			payload: `{"quota":100,"quotaUsed":10,"currentMonth":"2026-12"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["quota"] != 100 || out["quotaUsed"] != 10 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newEagleDocTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("api-key") != "eagle-secret" {
					t.Errorf("api-key = %q", r.Header.Get("api-key"))
				}
				if tc.action == "eagle_doc.process_finance_document" {
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Errorf("multipart: %v", err)
					}
					file, header, err := r.FormFile("file")
					if err != nil {
						t.Errorf("file part: %v", err)
					} else {
						if header.Filename != "invoice.pdf" {
							t.Errorf("filename = %q", header.Filename)
						}
						_ = file.Close()
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: eagleDocCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestEagleDocValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEagleDocTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow eagle-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"eagle_doc.process_finance_document", nil},
		{"eagle_doc.process_finance_document", map[string]any{"contentBase64": "!!!", "fileName": "a.pdf"}},
		{"eagle_doc.process_finance_document", map[string]any{"contentBase64": "SGVsbG8=", "fileName": "a.pdf", "privacy": "yes"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: eagleDocCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "eagle_doc.get_quota", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eagle_doc.get_quota", Credentials: eagleDocCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "eagle-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad eagle-secret"}`))
	})
	errorExecutor := &EagleDocExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eagle_doc.get_quota", Credentials: eagleDocCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "eagle-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "eagle_doc.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
