package productivity

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bloomerangTestCredentials = `{"apiKey":"bloomerang-key"}`

func bloomerangTestExecutor(server *httptest.Server) *bloomerangExecutor {
	return &bloomerangExecutor{client: server.Client(), baseURL: server.URL}
}

func bloomerangExecute(executor *bloomerangExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBloomerangActions(t *testing.T) {
	t.Parallel()
	var method, path, apiKey string
	var query url.Values
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey, query = r.Method, r.URL.Path, r.Header.Get("X-API-KEY"), r.URL.Query()
		_, _ = io.WriteString(w, response)
	})
	executor := bloomerangTestExecutor(server)

	response = `{"Total":2,"TotalFiltered":1,"Start":0,"ResultCount":1,"Results":[{"Id":7,"FullName":"Alice"}]}`
	out, err := bloomerangExecute(executor, "bloomerang.list_constituents", map[string]any{
		"ids": []any{float64(7), float64(8)}, "skip": float64(0), "take": float64(25),
		"isFavorite": true, "type": "Individual", "lastModified": "2026-01-01T00:00:00Z",
	}, bloomerangTestCredentials)
	if err != nil {
		t.Fatalf("list constituents: %v", err)
	}
	if method != http.MethodGet || path != "/constituents" || apiKey != "bloomerang-key" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	if query.Get("id") != "7|8" || query.Get("skip") != "0" || query.Get("take") != "25" ||
		query.Get("isFavorite") != "true" || query.Get("type") != "Individual" {
		t.Fatalf("query = %v", query)
	}
	list := out.(map[string]any)
	if list["total"] != 2 || list["totalFiltered"] != 1 || list["start"] != 0 || list["resultCount"] != 1 {
		t.Fatalf("list = %#v", list)
	}
	if records := list["records"].([]any); len(records) != 1 || records[0].(map[string]any)["FullName"] != "Alice" {
		t.Fatalf("records = %#v", list["records"])
	}

	response = `{"Total":0,"TotalFiltered":0,"Start":0,"ResultCount":0,"Results":[]}`
	if _, err := bloomerangExecute(executor, "bloomerang.search_constituents", map[string]any{
		"search": "alice", "take": float64(5),
	}, bloomerangTestCredentials); err != nil {
		t.Fatalf("search constituents: %v", err)
	}
	if path != "/constituents/search" || query.Get("search") != "alice" || query.Get("take") != "5" {
		t.Fatalf("request = %s query=%v", path, query)
	}

	response = `{"Id":7,"FullName":"Alice"}`
	out, err = bloomerangExecute(executor, "bloomerang.get_constituent", map[string]any{"constituentId": float64(7)}, bloomerangTestCredentials)
	if err != nil {
		t.Fatalf("get constituent: %v", err)
	}
	if path != "/constituent/7" {
		t.Fatalf("path = %s", path)
	}
	if constituent := out.(map[string]any)["constituent"].(map[string]any); constituent["FullName"] != "Alice" {
		t.Fatalf("constituent = %#v", constituent)
	}
}

func TestBloomerangInvalidInput(t *testing.T) {
	t.Parallel()
	executor := bloomerangTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"bloomerang.search_constituents", map[string]any{}},
		{"bloomerang.get_constituent", map[string]any{}},
		{"bloomerang.get_constituent", map[string]any{"constituentId": float64(0)}},
		{"bloomerang.list_constituents", map[string]any{"skip": "bad"}},
	} {
		_, err := bloomerangExecute(executor, test.action, test.input, bloomerangTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := bloomerangExecute(executor, "bloomerang.unknown", map[string]any{}, bloomerangTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBloomerangUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"Message":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := bloomerangTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := bloomerangExecute(executor, "bloomerang.list_constituents", map[string]any{}, bloomerangTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `not json`
	_, err := bloomerangExecute(executor, "bloomerang.list_constituents", map[string]any{}, bloomerangTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `{"Total":"bad","TotalFiltered":0,"Start":0,"ResultCount":0,"Results":[]}`
	_, err = bloomerangExecute(executor, "bloomerang.list_constituents", map[string]any{}, bloomerangTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBloomerangCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := bloomerangTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := bloomerangExecute(executor, "bloomerang.list_constituents", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBloomerangIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"Name":"Alice","UserName":"alice"}`)
	})
	identity, err := bloomerangTestExecutor(server).QueryIdentity(context.Background(), bloomerangTestCredentials)
	if err != nil || identity != "Alice" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"Message":"bad key"}`)
	})
	_, err = bloomerangTestExecutor(server).QueryIdentity(context.Background(), bloomerangTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
