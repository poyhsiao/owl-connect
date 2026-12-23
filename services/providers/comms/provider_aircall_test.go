package comms

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestAircallActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastMethod, lastPath, lastQuery string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		if user, pass, ok := r.BasicAuth(); !ok || user != "api-id" || pass != "token" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		meta := `"meta":{"count":1,"total":2,"current_page":1,"per_page":10,"next_page_link":" next ","previous_page_link":null}`
		switch r.URL.Path {
		case "/v1/ping":
			_, _ = io.WriteString(w, `pong`)
		case "/v2/users":
			_, _ = io.WriteString(w, `{"users":[{"id":1,"name":"Kim"}],`+meta+`}`)
		case "/v2/users/5":
			_, _ = io.WriteString(w, `{"user":{"id":5,"name":"Kim"}}`)
		case "/v1/teams":
			_, _ = io.WriteString(w, `{"teams":[{"id":2}],`+meta+`}`)
		case "/v1/teams/2":
			_, _ = io.WriteString(w, `{"team":{"id":2}}`)
		case "/v1/numbers":
			_, _ = io.WriteString(w, `{"numbers":[{"id":3,"digits":"+1"}],`+meta+`}`)
		case "/v1/numbers/3":
			_, _ = io.WriteString(w, `{"number":{"id":3}}`)
		case "/v1/contacts":
			_, _ = io.WriteString(w, `{"contacts":[{"id":4}],`+meta+`}`)
		case "/v1/contacts/4":
			_, _ = io.WriteString(w, `{"contact":{"id":4}}`)
		case "/v1/calls":
			_, _ = io.WriteString(w, `{"calls":[{"id":6}],`+meta+`}`)
		case "/v1/calls/7":
			_, _ = io.WriteString(w, `{"call":{"id":7}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := &aircallExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"token","apiId":"api-id"}`
	ctx := context.Background()

	for _, test := range []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"aircall.list_users", map[string]any{"page": float64(2), "perPage": float64(5)}, "/v2/users", "page=2&per_page=5"},
		{"aircall.get_user", map[string]any{"id": float64(5)}, "/v2/users/5", ""},
		{"aircall.list_teams", map[string]any{"page": "3"}, "/v1/teams", "page=3"},
		{"aircall.get_team", map[string]any{"id": float64(2)}, "/v1/teams/2", ""},
		{"aircall.list_numbers", map[string]any{}, "/v1/numbers", ""},
		{"aircall.get_number", map[string]any{"id": float64(3)}, "/v1/numbers/3", ""},
		{"aircall.list_contacts", map[string]any{"order": " desc ", "perPage": float64(4)}, "/v1/contacts", "order=desc&per_page=4"},
		{"aircall.get_contact", map[string]any{"id": float64(4)}, "/v1/contacts/4", ""},
		{
			"aircall.list_calls",
			map[string]any{"from": "100", "to": "200", "order": "asc", "fetchContact": true, "fetchShortUrls": false, "fetchCallTimeline": true},
			"/v1/calls",
			"fetch_call_timeline=true&fetch_contact=true&fetch_short_urls=false&from=100&order=asc&to=200",
		},
		{"aircall.get_call", map[string]any{"id": float64(7), "fetchContact": true}, "/v1/calls/7", "fetch_contact=true"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if lastMethod != http.MethodGet || lastPath != test.path || lastQuery != test.query {
			t.Fatalf("%s request = %s %s?%s, want GET %s?%s", test.action, lastMethod, lastPath, lastQuery, test.path, test.query)
		}
		record := out.(map[string]any)
		if raw, ok := record["raw"]; ok && raw == nil {
			t.Fatalf("%s raw = nil", test.action)
		}
		if pagination, ok := record["pagination"].(map[string]any); ok {
			if pagination["count"] != int64(1) || pagination["total"] != int64(2) || pagination["currentPage"] != int64(1) ||
				pagination["perPage"] != int64(10) || pagination["nextPageLink"] != "next" || pagination["previousPageLink"] != nil {
				t.Fatalf("%s pagination = %#v", test.action, pagination)
			}
		}
	}

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.get_user", Input: map[string]any{"id": float64(5)}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if out.(map[string]any)["user"].(map[string]any)["name"] != "Kim" {
		t.Fatalf("get user = %#v", out)
	}
}

func TestAircallErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"users":[],"meta":{"count":0,"total":0,"current_page":1,"per_page":10,"next_page_link":null,"previous_page_link":null}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	executor := &aircallExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"token","apiId":"api-id"}`
	ctx := context.Background()

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"aircall.get_user", map[string]any{}},
		{"aircall.get_user", map[string]any{"id": float64(0)}},
		{"aircall.get_user", map[string]any{"id": "5"}},
		{"aircall.list_users", map[string]any{"page": "abc"}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, credential := range []string{"", "not-json", `{"apiKey":"token"}`, `{"apiId":"api-id"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.list_users", Input: map[string]any{}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.unknown", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusUnprocessableEntity, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.list_users", Input: map[string]any{}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.list_users", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	body = `{"users":[],"meta":{}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aircall.list_users", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAircallIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `pong`)
	})
	executor := &aircallExecutor{client: server.Client(), apiURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), `{"apiKey":"token","apiId":"api-id"}`)
	if err != nil || identity != "aircall:api-id" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if lastPath != "/v1/ping" {
		t.Fatalf("identity path = %q", lastPath)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), `{"apiKey":"token","apiId":"api-id"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
