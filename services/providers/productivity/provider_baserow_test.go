package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const baserowTestCredentials = `{"apiKey":"db-token"}`

func baserowTestExecutor(server *httptest.Server) *baserowExecutor {
	return &baserowExecutor{client: server.Client(), baseURL: server.URL}
}

func baserowExecute(executor *baserowExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBaserowActions(t *testing.T) {
	t.Parallel()
	var method, path, token string
	var query url.Values
	var body map[string]any
	status := http.StatusOK
	response := `[]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, token = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := baserowTestExecutor(server)

	response = `[{"id":5,"name":"contacts","database_id":2}]`
	out, err := baserowExecute(executor, "baserow.list_tables", map[string]any{}, baserowTestCredentials)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	if method != http.MethodGet || path != "/api/database/tables/all-tables/" || token != "Token db-token" {
		t.Fatalf("request = %s %s token=%s", method, path, token)
	}
	if tables := out.(map[string]any)["tables"].([]any); len(tables) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"count":2,"next":"https://next","previous":null,"results":[{"id":1},{"id":2}]}`
	out, err = baserowExecute(executor, "baserow.list_table_rows", map[string]any{
		"tableId": float64(5), "userFieldNames": true, "search": "ada", "orderBy": "-id",
		"filters": []any{map[string]any{"field": "field_1", "type": "equal", "value": "value"}}, "filterType": "OR", "page": float64(2), "size": float64(50),
	}, baserowTestCredentials)
	if err != nil {
		t.Fatalf("list rows: %v", err)
	}
	if path != "/api/database/rows/table/5/" {
		t.Fatalf("path = %s", path)
	}
	if query.Get("user_field_names") != "true" || query.Get("search") != "ada" || query.Get("order_by") != "-id" ||
		query.Get("filter_type") != "OR" || query.Get("filters") != `[{"field":"field_1","type":"equal","value":"value"}]` ||
		query.Get("page") != "2" || query.Get("size") != "50" {
		t.Fatalf("query = %s", query.Encode())
	}
	rows := out.(map[string]any)
	if rows["count"] != 2 || rows["next"] != "https://next" || rows["previous"] != nil || len(rows["rows"].([]any)) != 2 {
		t.Fatalf("out = %#v", rows)
	}

	response = `{"id":1,"name":"row"}`
	out, err = baserowExecute(executor, "baserow.create_table_row", map[string]any{
		"tableId": float64(5), "row": map[string]any{"name": "row"},
	}, baserowTestCredentials)
	if err != nil {
		t.Fatalf("create row: %v", err)
	}
	if method != http.MethodPost || path != "/api/database/rows/table/5/" || body["name"] != "row" {
		t.Fatalf("request = %s %s body=%#v", method, path, body)
	}
	if row := out.(map[string]any)["row"].(map[string]any); row["id"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":1,"name":"updated"}`
	if _, err := baserowExecute(executor, "baserow.update_table_row", map[string]any{
		"tableId": float64(5), "rowId": float64(1), "row": map[string]any{"name": "updated"},
	}, baserowTestCredentials); err != nil {
		t.Fatalf("update row: %v", err)
	}
	if method != http.MethodPatch || path != "/api/database/rows/table/5/1/" {
		t.Fatalf("request = %s %s", method, path)
	}

	status = http.StatusNoContent
	response = ``
	out, err = baserowExecute(executor, "baserow.delete_table_row", map[string]any{
		"tableId": float64(5), "rowId": float64(1),
	}, baserowTestCredentials)
	if err != nil {
		t.Fatalf("delete row: %v", err)
	}
	if method != http.MethodDelete || out.(map[string]any)["deleted"] != true || out.(map[string]any)["rowId"] != 1 {
		t.Fatalf("request = %s out = %#v", method, out)
	}
}

func TestBaserowIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"id":5,"name":"contacts"}]`)
	})
	executor := baserowTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), baserowTestCredentials)
	if err != nil || identity != "baserow:table:5" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad token"}`)
	})
	executor = baserowTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), baserowTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBaserowInvalidInput(t *testing.T) {
	t.Parallel()
	executor := baserowTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"baserow.list_table_fields", map[string]any{}},
		{"baserow.get_table_row", map[string]any{"tableId": float64(1)}},
		{"baserow.create_table_row", map[string]any{"tableId": float64(1)}},
		{"baserow.list_table_rows", map[string]any{"tableId": float64(1), "size": float64(201)}},
		{"baserow.list_table_rows", map[string]any{"tableId": float64(1), "page": float64(0)}},
		{"baserow.list_table_rows", map[string]any{"tableId": float64(1), "filters": "nope"}},
	} {
		_, err := baserowExecute(executor, test.action, test.input, baserowTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := baserowExecute(executor, "baserow.unknown", map[string]any{}, baserowTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBaserowUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"detail":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := baserowTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := baserowExecute(executor, "baserow.list_tables", map[string]any{}, baserowTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `not json`
	_, err := baserowExecute(executor, "baserow.list_tables", map[string]any{}, baserowTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBaserowCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := baserowTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := baserowExecute(executor, "baserow.list_tables", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
