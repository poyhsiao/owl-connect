package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const builtwithTestCredentials = `{"apiKey":"test-key"}`

func newBuiltwithTestExecutor(t *testing.T, handler http.HandlerFunc) *builtwithExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBuiltwithExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBuiltwithLookupDomainProfile(t *testing.T) {
	t.Parallel()

	var path, query string
	executor := newBuiltwithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{
			"Results": [{
				"Lookup": "example.com",
				"FirstIndexed": 100,
				"LastIndexed": 200,
				"SalesRevenue": 5.5,
				"IsDB": "True",
				"Result": {
					"Spend": 12,
					"SpendHistory": [{"D": 1, "S": 2}, {"date": 3, "spend": 4}],
					"Paths": [{
						"Domain": "example.com",
						"Url": "/",
						"SubDomain": "www",
						"Technologies": [{"Name": "React", "Categories": ["JS"], "FirstDetected": 9}]
					}]
				},
				"Meta": {"CompanyName": "Example", "Majestic": 42},
				"Attributes": {"hits": 3, "ignored": "x"}
			}],
			"Errors": []
		}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "builtwith.lookup_domain_profile",
		Input:       map[string]any{"lookup": " example.com ", "includeLiveOnly": true},
		Credentials: builtwithTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_domain_profile: %v", err)
	}
	if path != "/v22/api.json" {
		t.Fatalf("path = %q", path)
	}
	for _, fragment := range []string{"KEY=test-key", "LOOKUP=example.com", "NOPII=yes", "NOMETA=yes", "LIVEONLY=yes"} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query %q missing %q", query, fragment)
		}
	}

	payload := out.(map[string]any)
	result := payload["results"].([]any)[0].(map[string]any)
	if result["lookup"] != "example.com" || result["firstIndexed"] != float64(100) || result["lastIndexed"] != float64(200) {
		t.Fatalf("result = %#v", result)
	}
	if result["spend"] != float64(12) || len(result["spendHistory"].([]any)) != 2 {
		t.Fatalf("spend = %#v", result)
	}
	pathEntry := result["paths"].([]any)[0].(map[string]any)
	if pathEntry["subdomain"] != "www" {
		t.Fatalf("path = %#v", pathEntry)
	}
	technology := pathEntry["technologies"].([]any)[0].(map[string]any)
	if technology["name"] != "React" || technology["firstDetected"] != float64(9) {
		t.Fatalf("technology = %#v", technology)
	}
	meta := result["meta"].(map[string]any)
	if meta["companyName"] != "Example" || meta["majestic"] != float64(42) {
		t.Fatalf("meta = %#v", meta)
	}
	attributes := result["attributes"].(map[string]any)
	if attributes["hits"] != float64(3) || len(attributes) != 1 {
		t.Fatalf("attributes = %#v", attributes)
	}
	if len(payload["errors"].([]any)) != 0 {
		t.Fatalf("errors = %#v", payload["errors"])
	}
}

func TestBuiltwithLookupDomainSummary(t *testing.T) {
	t.Parallel()

	executor := newBuiltwithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/free1/api.json" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"domain":"example.com","first":1,"last":2,"groups":[{"name":"g","live":1,"dead":2,"latest":3,"oldest":4,"categories":[{"name":"c","live":1,"dead":1,"latest":2,"oldest":3}]}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "builtwith.lookup_domain_summary",
		Input:       map[string]any{"lookup": "example.com"},
		Credentials: builtwithTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_domain_summary: %v", err)
	}
	group := out.(map[string]any)["groups"].([]any)[0].(map[string]any)
	if group["name"] != "g" || len(group["categories"].([]any)) != 1 {
		t.Fatalf("group = %#v", group)
	}
}

func TestBuiltwithPartialErrors(t *testing.T) {
	t.Parallel()

	executor := newBuiltwithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Results":[],"Errors":[{"Message":"bad lookup","Code":7}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "builtwith.lookup_domain_profile",
		Input:       map[string]any{"lookup": "example.com"},
		Credentials: builtwithTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_domain_profile: %v", err)
	}
	errors := out.(map[string]any)["errors"].([]any)
	if len(errors) != 1 || errors[0].(map[string]any)["message"] != "bad lookup" || errors[0].(map[string]any)["code"] != float64(7) {
		t.Fatalf("errors = %#v", errors)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "builtwith.lookup_domain_profile",
		Credentials: builtwithTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestBuiltwithUpstreamError(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		status int
		code   string
		http   int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusNotFound, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusForbidden, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		executor := newBuiltwithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(`{"Message":"boom"}`))
		})

		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "builtwith.lookup_domain_profile",
			Input:       map[string]any{"lookup": "example.com"},
			Credentials: builtwithTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.http)
	}
}

func TestBuiltwithCredentialError(t *testing.T) {
	t.Parallel()

	executor := newBuiltwithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "builtwith.lookup_domain_profile",
		Input:    map[string]any{"lookup": "example.com"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
