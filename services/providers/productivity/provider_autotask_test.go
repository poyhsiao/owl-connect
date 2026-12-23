package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const autotaskTestCredentials = `{"apiKey":"user@example.com","secret":"s3cret","integrationCode":"int-code","apiBaseUrl":"https://webservices.autotask.net/atservicesrest"}`

func autotaskTestExecutor(t *testing.T, handler http.HandlerFunc) *autotaskExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &autotaskExecutor{client: server.Client(), baseURL: server.URL, zoneBaseURL: server.URL}
}

func autotaskExecute(executor *autotaskExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAutotaskRequests(t *testing.T) {
	t.Parallel()
	var method, path, username, secret, integrationCode, user string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		username, secret, integrationCode = r.Header.Get("Username"), r.Header.Get("Secret"), r.Header.Get("APIIntegrationcode")
		user = r.URL.Query().Get("user")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		switch r.URL.Path {
		case "/v1.0/zoneInformation":
			_, _ = io.WriteString(w, `{"url":"https://webservices2.autotask.net/atservicesrest/api","zoneName":"zone1","webUrl":"https://ww1.autotask.net","ci":7}`)
		case "/v1.0/Companies/query":
			_, _ = io.WriteString(w, `{"items":[{"id":1},{"id":2}],"pageDetails":{"count":2,"nextPageUrl":null}}`)
		case "/v1.0/Contacts/query":
			_, _ = io.WriteString(w, `{"items":[]}`)
		case "/v1.0/Contacts/5":
			_, _ = io.WriteString(w, `{"item":{"id":5,"firstName":"Ada"}}`)
		case "/v1.0/Tickets/entityInformation/fields":
			_, _ = io.WriteString(w, `{"fields":[{"name":"id"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	executor := &autotaskExecutor{client: server.Client(), baseURL: server.URL, zoneBaseURL: server.URL}

	out, err := autotaskExecute(executor, "autotask.get_zone_information", map[string]any{}, autotaskTestCredentials)
	if err != nil {
		t.Fatalf("zone information: %v", err)
	}
	if method != http.MethodGet || path != "/v1.0/zoneInformation" || user != "user@example.com" {
		t.Fatalf("request = %s %s user=%s", method, path, user)
	}
	zone := out.(map[string]any)
	if zone["apiBaseUrl"] != "https://webservices2.autotask.net/atservicesrest" || zone["ci"] != 7 || zone["zoneName"] != "zone1" {
		t.Fatalf("zone = %#v", zone)
	}

	out, err = autotaskExecute(executor, "autotask.query_records", map[string]any{
		"entity":        "Companies",
		"filter":        []any{map[string]any{"op": "eq", "field": "id", "value": 1}},
		"includeFields": []any{"id", "companyName"},
		"maxRecords":    10,
	}, autotaskTestCredentials)
	if err != nil {
		t.Fatalf("query records: %v", err)
	}
	if method != http.MethodPost || path != "/v1.0/Companies/query" ||
		username != "user@example.com" || secret != "s3cret" || integrationCode != "int-code" {
		t.Fatalf("request = %s %s headers=%s/%s/%s", method, path, username, secret, integrationCode)
	}
	if body["MaxRecords"] != float64(10) || len(body["IncludeFields"].([]any)) != 2 || len(body["filter"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}
	query := out.(map[string]any)
	if len(query["items"].([]any)) != 2 || query["pageDetails"].(map[string]any)["count"] != float64(2) {
		t.Fatalf("query out = %#v", query)
	}

	out, err = autotaskExecute(executor, "autotask.query_records", map[string]any{"entity": "Contacts"}, autotaskTestCredentials)
	if err != nil {
		t.Fatalf("query default filter: %v", err)
	}
	if filters := body["filter"].([]any); len(filters) != 1 || filters[0].(map[string]any)["op"] != "exist" || filters[0].(map[string]any)["field"] != "id" {
		t.Fatalf("default filter = %#v", body["filter"])
	}
	_ = out

	out, err = autotaskExecute(executor, "autotask.get_record", map[string]any{"entity": "Contacts", "id": 5}, autotaskTestCredentials)
	if err != nil {
		t.Fatalf("get record: %v", err)
	}
	if method != http.MethodGet || path != "/v1.0/Contacts/5" || out.(map[string]any)["item"].(map[string]any)["firstName"] != "Ada" {
		t.Fatalf("request = %s %s out=%#v", method, path, out)
	}

	out, err = autotaskExecute(executor, "autotask.get_entity_information", map[string]any{"entity": "Tickets", "section": "fields"}, autotaskTestCredentials)
	if err != nil {
		t.Fatalf("entity information: %v", err)
	}
	if path != "/v1.0/Tickets/entityInformation/fields" || out.(map[string]any)["information"].(map[string]any)["fields"] == nil {
		t.Fatalf("request = %s out=%#v", path, out)
	}
}

func TestAutotaskInvalidInput(t *testing.T) {
	t.Parallel()
	executor := autotaskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"autotask.query_records", map[string]any{"entity": "Accounts"}},
		{"autotask.query_records", map[string]any{}},
		{"autotask.query_records", map[string]any{"entity": "Companies", "filter": []any{}}},
		{"autotask.query_records", map[string]any{"entity": "Companies", "includeFields": "id"}},
		{"autotask.get_record", map[string]any{"entity": "Contacts"}},
		{"autotask.get_record", map[string]any{"entity": "Contacts", "id": 0}},
		{"autotask.get_record", map[string]any{"entity": "Contacts", "id": 1.5}},
		{"autotask.get_entity_information", map[string]any{}},
	} {
		_, err := autotaskExecute(executor, test.action, test.input, autotaskTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := autotaskExecute(executor, "autotask.unknown", nil, autotaskTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAutotaskUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"errors":["autotask says no s3cret"]}`)
	})
	executor := &autotaskExecutor{client: server.Client(), baseURL: server.URL, zoneBaseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := autotaskExecute(executor, "autotask.query_records", map[string]any{"entity": "Companies"}, autotaskTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Fatalf("error leaked the secret: %v", err)
		}
	}
}

func TestAutotaskCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := autotaskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"user@example.com","integrationCode":"int-code","apiBaseUrl":"https://webservices.autotask.net/atservicesrest"}`,
		`{"apiKey":"user@example.com","secret":"s3cret","apiBaseUrl":"https://webservices.autotask.net/atservicesrest"}`,
		`{"apiKey":"user@example.com","secret":"s3cret","integrationCode":"int-code"}`,
		`{"apiKey":"user@example.com","secret":"s3cret","integrationCode":"int-code","apiBaseUrl":"http://webservices.autotask.net/atservicesrest"}`,
		`{"apiKey":"user@example.com","secret":"s3cret","integrationCode":"int-code","apiBaseUrl":"https://evil.example.com/atservicesrest"}`,
		`{"apiKey":"user@example.com","secret":"s3cret","integrationCode":"int-code","apiBaseUrl":"https://webservices.autotask.net/api"}`,
	} {
		_, err := autotaskExecute(executor, "autotask.query_records", map[string]any{"entity": "Companies"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
