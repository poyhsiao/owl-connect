package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const drimifyTestCredentials = `{"apiKey":"test-key"}`

func newDrimifyTestExecutor(t *testing.T, handler http.HandlerFunc) *drimifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDrimifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDrimifyListAppDataCollections(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("X-AUTH-TOKEN"), r.URL.Query()
		if r.URL.Path != "/api/app_data_collections" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"id":1,"email":"a@example.com"},{"id":2}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "drimify.list_app_data_collections",
		Input: map[string]any{
			"page": float64(2), "itemsPerPage": float64(10), "app": "my-app", "createdSince": "2026-01-01T00:00:00",
		},
		Credentials: drimifyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_app_data_collections: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("X-AUTH-TOKEN = %q", gotKey)
	}
	for name, want := range map[string]string{"page": "2", "itemsPerPage": "10", "app": "my-app", "createdSince": "2026-01-01T00:00:00"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	if _, ok := gotQuery["sessionId"]; ok {
		t.Fatalf("sessionId should be omitted: %#v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["count"] != 2 || payload["page"] != 2 || payload["itemsPerPage"] != 10 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestDrimifyListDefaults(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `[]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "drimify.list_app_data_collections", Credentials: drimifyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_app_data_collections: %v", err)
	}
	if gotQuery.Get("page") != "1" || gotQuery.Get("itemsPerPage") != "500" {
		t.Fatalf("query = %#v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["count"] != 0 || payload["page"] != 1 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestDrimifyGetAppDataCollection(t *testing.T) {
	t.Parallel()

	var gotPath string
	executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"id":7,"email":"a@example.com"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "drimify.get_app_data_collection", Input: map[string]any{"id": "7"},
		Credentials: drimifyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_app_data_collection: %v", err)
	}
	if gotPath != "/api/app_data_collections/7" {
		t.Fatalf("path = %q", gotPath)
	}
	record := out.(map[string]any)["record"].(map[string]any)
	if record["id"] != float64(7) {
		t.Fatalf("record = %#v", record)
	}
}

func TestDrimifyInputValidation(t *testing.T) {
	t.Parallel()

	executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"zero page", "drimify.list_app_data_collections", map[string]any{"page": float64(0)}},
		{"non-integer page", "drimify.list_app_data_collections", map[string]any{"page": 1.5}},
		{"items per page too high", "drimify.list_app_data_collections", map[string]any{"itemsPerPage": float64(501)}},
		{"created since without app", "drimify.list_app_data_collections", map[string]any{"createdSince": "2026-01-01"}},
		{"missing id", "drimify.get_app_data_collection", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: drimifyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDrimifyMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
		body   string
	}{
		{"list not array", "drimify.list_app_data_collections", nil, `{}`},
		{"list item not object", "drimify.list_app_data_collections", nil, `[1]`},
		{"list empty body", "drimify.list_app_data_collections", nil, ``},
		{"get not object", "drimify.get_app_data_collection", map[string]any{"id": "1"}, `[]`},
		{"get empty body", "drimify.get_app_data_collection", map[string]any{"id": "1"}, ``},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: drimifyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestDrimifyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"detail":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"title":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "drimify.list_app_data_collections", Credentials: drimifyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestDrimifyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDrimifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "drimify.list_app_data_collections", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDrimifyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewDrimifyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "drimify.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
