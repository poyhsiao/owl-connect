package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const usptoTestCredentials = `{"apiKey":"uspto-secret"}`

func newUsptoTestExecutor(t *testing.T, handler http.HandlerFunc) *usptoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUsptoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUsptoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, accept, response, wantKey string
		input                                   map[string]any
	}{
		{action: "uspto.get_trademark_case_status", path: "/ts/cd/casestatus/sn78787878/info.xml", accept: "application/xml",
			response: `<case status="live"/>`, wantKey: "xml", input: map[string]any{"serialNumber": "78787878"}},
		{action: "uspto.get_trademark_documents_metadata", path: "/ts/cd/casedocs/bundle.xml", accept: "application/xml",
			response: `<documents/>`, wantKey: "xml", input: map[string]any{"serialNumber": "78787878", "sort": "asc"}},
		{action: "uspto.get_trademark_case_last_update", path: "/last-update/info.json", accept: "application/json",
			response: `{"caseUpdateInfo":[{"serialNumber":"78787878"}]}`, wantKey: "serialNumber", input: map[string]any{"serialNumber": "78787878"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newUsptoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.Header.Get("USPTO-API-KEY"); got != "uspto-secret" {
					t.Errorf("USPTO-API-KEY = %q", got)
				}
				if got := r.Header.Get("accept"); got != tc.accept {
					t.Errorf("accept = %q, want %q", got, tc.accept)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: usptoTestCredentials, Input: tc.input,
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

func TestUsptoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUsptoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`invalid uspto-secret`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uspto.get_trademark_case_status", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uspto.get_trademark_case_status", Credentials: usptoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uspto.unknown", Credentials: usptoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uspto.get_trademark_case_status", Credentials: usptoTestCredentials,
		Input: map[string]any{"serialNumber": "78787878"}})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, contract.ErrInvalidInput.Status)
	if strings.Contains(err.Error(), "uspto-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUsptoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`slow down`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uspto.get_trademark_case_status", Credentials: usptoTestCredentials,
		Input: map[string]any{"serialNumber": "78787878"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
