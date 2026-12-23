package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const checkTestCredentials = `{"apiKey":"test-key","environment":"sandbox"}`

func checkTestExecutor(t *testing.T, handler http.HandlerFunc) *checkExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCheckExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func checkExecute(executor *checkExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCheckActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastMethod, lastAuth string
	var lastQuery url.Values
	var lastBody map[string]any
	executor := checkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod, lastQuery, lastAuth = r.URL.Path, r.Method, r.URL.Query(), r.Header.Get("authorization")
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &lastBody)
			}
		}
		switch r.URL.Path {
		case "/addresses/validate":
			_, _ = io.WriteString(w, `{"line1":"1 Main St","city":"Austin","state":"TX","zip":"78701"}`)
		case "/agencies":
			_, _ = io.WriteString(w, `{"next":"https://sandbox.checkhq.com/agencies?cursor=2","previous":null,"results":[{"id":"a1","label":"IRS","jurisdiction":"us"}]}`)
		case "/agencies/a1":
			_, _ = io.WriteString(w, `{"id":"a1","label":"IRS","jurisdiction":"us"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := checkExecute(executor, "check.validate_address", map[string]any{
		"line1":      "1 Main St",
		"city":       "Austin",
		"state":      "TX",
		"postalCode": "78701",
		"country":    "US",
	}, checkTestCredentials)
	if err != nil {
		t.Fatalf("validate_address: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody["postal_code"] != "78701" || lastBody["country"] != "US" || lastAuth != "Bearer test-key" {
		t.Fatalf("method=%s body=%v auth=%s", lastMethod, lastBody, lastAuth)
	}
	if out.(map[string]any)["result"].(map[string]any)["city"] != "Austin" {
		t.Fatalf("out = %#v", out)
	}

	out, err = checkExecute(executor, "check.list_agencies", map[string]any{
		"ids":           []any{"a1", "a2"},
		"jurisdictions": []any{"us"},
		"labelContains": "IRS",
		"limit":         float64(50),
	}, checkTestCredentials)
	if err != nil {
		t.Fatalf("list_agencies: %v", err)
	}
	if lastPath != "/agencies" || len(lastQuery["id"]) != 2 || lastQuery.Get("jurisdiction") != "us" || lastQuery.Get("label_contains") != "IRS" || lastQuery.Get("limit") != "50" {
		t.Fatalf("path=%s query=%v", lastPath, lastQuery)
	}
	agencies := out.(map[string]any)
	if agencies["next"] != "https://sandbox.checkhq.com/agencies?cursor=2" || agencies["previous"] != nil || len(agencies["agencies"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = checkExecute(executor, "check.get_agency", map[string]any{"id": "a1"}, checkTestCredentials)
	if err != nil {
		t.Fatalf("get_agency: %v", err)
	}
	if lastPath != "/agencies/a1" || out.(map[string]any)["agency"].(map[string]any)["label"] != "IRS" {
		t.Fatalf("path=%s out=%#v", lastPath, out)
	}
}

func TestCheckInputErrors(t *testing.T) {
	t.Parallel()
	executor := checkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"check.validate_address", map[string]any{"city": "Austin", "state": "TX", "postalCode": "78701"}},
		{"check.validate_address", map[string]any{"line1": "1 Main", "state": "TX", "postalCode": "78701"}},
		{"check.get_agency", map[string]any{}},
		{"check.list_agencies", map[string]any{"limit": "many"}},
	} {
		_, err := checkExecute(executor, test.action, test.input, checkTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := checkExecute(executor, "check.unknown", map[string]any{}, checkTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCheckUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{http.StatusForbidden, `{"message":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":{"message":"bad"}}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
		{http.StatusOK, `{"id":"a1","jurisdiction":"us"}`, "provider_error"},
	}
	for _, test := range tests {
		executor := checkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := checkExecute(executor, "check.get_agency", map[string]any{"id": "a1"}, checkTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestCheckCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := checkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key","environment":"prod"}`} {
		_, err := checkExecute(executor, "check.get_agency", map[string]any{"id": "a1"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
