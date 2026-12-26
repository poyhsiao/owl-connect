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

const simplesatTestCredentials = `{"apiKey":"simplesat-secret"}`

func newSimplesatTestExecutor(t *testing.T, handler http.HandlerFunc) *simplesatExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimplesatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSimplesatActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody string
	executor := newSimplesatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-simplesat-token"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if strings.HasSuffix(gotPath, "/email") {
			_, _ = w.Write([]byte(`{"detail":"sent"}`))
			return
		}
		_, _ = w.Write([]byte(`{"surveys":[],"questions":[],"responses":[],"customers":[],"count":0,"next":null,"previous":null}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"simplesat.list_surveys", http.MethodGet, "/api/v1/surveys", map[string]any{"pageSize": float64(5)}},
		{"simplesat.list_questions", http.MethodGet, "/api/v1/questions", map[string]any{"surveyId": "s1"}},
		{"simplesat.search_responses", http.MethodPost, "/api/v1/responses/search", map[string]any{"startDate": "2026-01-01", "filters": []any{}}},
		{"simplesat.get_response", http.MethodGet, "/api/v1/responses/r1", map[string]any{"responseId": "r1"}},
		{"simplesat.list_customers", http.MethodGet, "/api/v1/customers", map[string]any{"subscribed": true}},
		{"simplesat.get_customer", http.MethodGet, "/api/v1/customers/c1", map[string]any{"customerId": "c1"}},
		{"simplesat.create_or_update_customer", http.MethodPost, "/api/v1/customers", map[string]any{"email": "a@example.com", "externalId": "ext-1"}},
		{"simplesat.send_survey_email", http.MethodPost, "/api/v1/surveys/tok/email", map[string]any{"surveyToken": "tok", "customer": map[string]any{"email": "a@example.com", "customAttributes": map[string]any{"k": "v"}}}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: simplesatTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotKey != "simplesat-secret" {
			t.Fatalf("%s got %s %s key=%s", tc.action, gotMethod, gotPath, gotKey)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "simplesat.list_surveys" && !strings.Contains(gotQuery, "page_size=5") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "simplesat.create_or_update_customer" && !strings.Contains(gotBody, `"external_id":"ext-1"`) {
			t.Fatalf("body=%s", gotBody)
		}
	}
}

func TestSimplesatValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimplesatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad simplesat-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplesat.get_customer", Credentials: simplesatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplesat.list_surveys", Credentials: simplesatTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "simplesat-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "simplesat.list_surveys", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplesat.unknown", Credentials: simplesatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
