package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const personaTestCredentials = `{"apiKey":"personasecret"}`

func newPersonaTestExecutor(t *testing.T, handler http.HandlerFunc) *personaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPersonaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPersonaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"list inquiries", "persona.list_inquiries", map[string]any{"page": map[string]any{"size": 5}}, http.MethodGet, "/inquiries"},
		{"get inquiry", "persona.get_inquiry", map[string]any{"inquiryId": "inq1"}, http.MethodGet, "/inquiries/inq1"},
		{"create inquiry", "persona.create_inquiry", map[string]any{"inquiryTemplateId": "t1", "idempotencyKey": "k1"}, http.MethodPost, "/inquiries"},
		{"update inquiry", "persona.update_inquiry", map[string]any{"inquiryId": "inq1", "note": "ok"}, http.MethodPatch, "/inquiries/inq1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPersonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "Bearer personasecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.name == "list inquiries" && r.URL.Query().Get("page[size]") != "5" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				if tc.name == "create inquiry" && r.Header.Get("idempotency-key") != "k1" {
					t.Errorf("idempotency-key = %q", r.Header.Get("idempotency-key"))
				}
				_, _ = w.Write([]byte(`{"data":{"id":"inq1","type":"inquiry","attributes":{"status":"created"}},"links":{"next":null},"included":[]}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: personaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPersonaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPersonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"bad personasecret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.list_inquiries", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.get_inquiry", Credentials: personaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.create_inquiry", Credentials: personaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "persona.list_inquiries", Credentials: personaTestCredentials,
		Input: map[string]any{"filter": map[string]any{"note": "x", "status": "pending"}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.unknown", Credentials: personaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.list_inquiries", Credentials: personaTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "personasecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPersonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"title":"slow down"}]}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "persona.list_inquiries", Credentials: personaTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
