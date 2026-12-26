package marketing

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func closeTestExecutor(t *testing.T, handler http.HandlerFunc) *closeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func closeExecute(executor *closeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCloseExecutorListLeads(t *testing.T) {
	t.Parallel()
	var query, authorization string
	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query, authorization = r.URL.RawQuery, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"data":[{"id":"l1"},{"id":"l2"}],"has_more":true}`)
	})

	out, err := closeExecute(executor, "close.list_leads", map[string]any{
		"limit":         float64(5),
		"skip":          float64(1),
		"includeFields": []any{"name", "status"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if authorization != "Basic c2VjcmV0Og==" {
		t.Fatalf("authorization = %q", authorization)
	}
	values, _ := url.ParseQuery(query)
	if values.Get("_limit") != "5" || values.Get("_skip") != "1" || values.Get("_fields") != "name,status" {
		t.Fatalf("query = %s", query)
	}
	result := out.(map[string]any)
	if result["hasMore"] != true || len(result["leads"].([]any)) != 2 {
		t.Fatalf("output = %#v", out)
	}
}

func TestCloseExecutorCreateLead(t *testing.T) {
	t.Parallel()
	var method, path, body string
	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = io.WriteString(w, `{"id":"l1","name":"Acme"}`)
	})

	out, err := closeExecute(executor, "close.create_lead", map[string]any{
		"name":        "Acme",
		"description": "prospect",
		"contacts": []any{map[string]any{
			"name":   "Ann",
			"emails": []any{map[string]any{"email": "ann@acme.co", "type": "office"}},
		}},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/lead/" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body != `{"contacts":[{"emails":[{"email":"ann@acme.co","type":"office"}],"name":"Ann"}],"description":"prospect","name":"Acme"}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["lead"].(map[string]any)["id"] != "l1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestCloseExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := closeExecute(executor, "close.get_lead", map[string]any{}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = closeExecute(executor, "close.update_lead", map[string]any{"leadId": "l1"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = closeExecute(executor, "close.create_contact", map[string]any{"name": "Ann"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = closeExecute(executor, "close.unknown", map[string]any{}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCloseExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"not found", http.StatusNotFound, `{"error":"missing lead"}`, "invalid_input"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"empty body", http.StatusOK, ``, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
		{"invalid list", http.StatusOK, `{"data":"nope"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := closeExecute(executor, "close.list_contacts", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCloseExecutorOpportunityNumericFields(t *testing.T) {
	t.Parallel()

	var bodies []string
	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		_, _ = io.WriteString(w, `{"id":"o1"}`)
	})

	_, err := closeExecute(executor, "close.create_opportunity", map[string]any{
		"leadId": "l1", "confidence": float64(80), "value": float64(12000),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("create_opportunity: %v", err)
	}
	_, err = closeExecute(executor, "close.update_opportunity", map[string]any{
		"opportunityId": "o1", "confidence": 90, "value": float64(25000),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("update_opportunity: %v", err)
	}
	want := []string{
		`{"confidence":80,"lead_id":"l1","value":12000}`,
		`{"confidence":90,"value":25000}`,
	}
	if len(bodies) != len(want) || bodies[0] != want[0] || bodies[1] != want[1] {
		t.Fatalf("bodies = %v, want %v", bodies, want)
	}
}

func TestCloseExecutorOpportunityNumericRange(t *testing.T) {
	t.Parallel()

	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, action := range []string{"close.create_opportunity", "close.update_opportunity"} {
		for _, field := range []string{"confidence", "value"} {
			for _, value := range []float64{1e30, -1e30, math.Inf(1), float64(math.MaxInt)} {
				input := map[string]any{"leadId": "l1", "opportunityId": "o1", field: value}
				_, err := closeExecute(executor, action, input, `{"apiKey":"secret"}`)
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	}
}

func TestCloseExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := closeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := closeExecute(executor, "close.list_leads", map[string]any{}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCloseProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewCloseProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/lead/", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
