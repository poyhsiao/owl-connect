package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const affinityTestCredentials = `{"apiKey":"secret"}`

func newAffinityTestExecutor(t *testing.T, handler http.HandlerFunc) *AffinityExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &AffinityExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAffinityGetCurrentUser(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/auth/whoami" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{
			"tenant": {"id": 1, "name": "Tenant", "subdomain": "tenant"},
			"user": {"id": 2, "firstName": "A", "emailAddress": "a@example.com"},
			"grant": {"type": "api-key", "scopes": ["read"], "createdAt": "2026-01-01T00:00:00Z"}
		}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinity.get_current_user",
		Credentials: affinityTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	record := out.(map[string]any)
	if record["user"].(map[string]any)["firstName"] != "A" || record["tenant"].(map[string]any)["id"] != float64(1) {
		t.Fatalf("output = %#v", record)
	}
}

func TestAffinityListPersons(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/persons" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("cursor") != "next" || query.Get("limit") != "10" {
			t.Fatalf("query = %#v", query)
		}
		if ids := query["ids"]; len(ids) != 2 || ids[0] != "1" || ids[1] != "2" {
			t.Fatalf("ids = %#v", ids)
		}
		if types := query["fieldTypes"]; len(types) != 1 || types[0] != "enriched" {
			t.Fatalf("fieldTypes = %#v", types)
		}
		_, _ = w.Write([]byte(`{
			"data": [{"id": 1, "firstName": "A"}],
			"pagination": {"nextUrl": "https://api.affinity.co/v2/persons?page=2", "prevUrl": null}
		}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinity.list_persons",
		Credentials: affinityTestCredentials,
		Input: map[string]any{
			"cursor":     "next",
			"limit":      10,
			"ids":        []any{1, 2},
			"fieldTypes": []any{"enriched"},
		},
	})
	if err != nil {
		t.Fatalf("list_persons: %v", err)
	}
	record := out.(map[string]any)
	if len(record["persons"].([]any)) != 1 {
		t.Fatalf("persons = %#v", record["persons"])
	}
	pagination := record["pagination"].(map[string]any)
	if pagination["nextUrl"] != "https://api.affinity.co/v2/persons?page=2" || pagination["prevUrl"] != nil {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestAffinityGetPerson(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/persons/5" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":5,"firstName":"A"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinity.get_person",
		Credentials: affinityTestCredentials,
		Input:       map[string]any{"personId": 5},
	})
	if err != nil {
		t.Fatalf("get_person: %v", err)
	}
	if out.(map[string]any)["person"].(map[string]any)["firstName"] != "A" {
		t.Fatalf("output = %#v", out)
	}
}

func TestAffinityInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{name: "missing person id", actionID: "affinity.get_person"},
		{name: "zero person id", actionID: "affinity.get_person", input: map[string]any{"personId": 0}},
		{name: "zero limit", actionID: "affinity.list_persons", input: map[string]any{"limit": 0}},
		{name: "ids not array", actionID: "affinity.list_persons", input: map[string]any{"ids": "1"}},
		{name: "blank field id", actionID: "affinity.list_persons", input: map[string]any{"fieldIds": []any{" "}}},
		{name: "missing list id", actionID: "affinity.list_saved_views"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: affinityTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAffinityCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "affinity.get_current_user",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAffinityUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusBadRequest, body: `{"errors":[{"message":"bad"}]}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "affinity.get_current_user",
				Credentials: affinityTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAffinityInvalidJSON(t *testing.T) {
	t.Parallel()

	executor := newAffinityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinity.get_current_user",
		Credentials: affinityTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
