package devtools

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestClickhouseExecuteQuery(t *testing.T) {
	t.Parallel()
	var query, database, basic string
	var params map[string][]string
	var sql string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sql = string(raw)
		params = r.URL.Query()
		database = r.URL.Query().Get("database")
		basic = r.Header.Get("authorization")
		query = r.URL.Query().Get("param_pattern")
		if r.URL.Query().Get("default_format") != "JSON" {
			t.Errorf("default_format missing")
		}
		_, _ = io.WriteString(w, `{"data":[{"x":1}],"meta":[{"name":"x","type":"UInt8"}],"rows":"1","statistics":{"elapsed":0.1,"rows_read":1,"bytes_read":10}}`)
	}))
	t.Cleanup(server.Close)
	executor := &clickhouseExecutor{client: server.Client()}
	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "clickhouse.execute_query",
		Input: map[string]any{
			"query": "SELECT {pattern:String}", "database": "analytics",
			"settings":         map[string]any{"max_threads": float64(2), "skip": []any{}},
			"maxExecutionTime": float64(30),
		},
		Credentials: `{"baseUrl":"` + server.URL + `","username":"user","password":"pass","defaultDatabase":"default"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if sql != "SELECT {pattern:String}" || database != "analytics" {
		t.Fatalf("sql = %q database = %q", sql, database)
	}
	if basic != "Basic dXNlcjpwYXNz" {
		t.Fatalf("authorization = %q", basic)
	}
	if params["max_threads"][0] != "2" || params["max_execution_time"][0] != "30" {
		t.Fatalf("params = %v", params)
	}
	record := out.(map[string]any)
	if record["rowCount"] != 1 {
		t.Fatalf("out = %#v", out)
	}
	if columns := record["columns"].([]any); len(columns) != 1 {
		t.Fatalf("columns = %#v", columns)
	}
	statistics := record["statistics"].(map[string]any)
	if statistics["elapsed"] != 0.1 || statistics["rowsRead"] != int64(1) || statistics["bytesRead"] != int64(10) {
		t.Fatalf("statistics = %#v", statistics)
	}
	_ = query
}

func TestClickhouseListTables(t *testing.T) {
	t.Parallel()
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sql := string(raw)
		queries = append(queries, sql)
		switch {
		case strings.Contains(sql, "FROM system.tables"):
			_, _ = io.WriteString(w, `{"data":[{"database":"db","name":"events","engine":"MergeTree","is_temporary":0,"total_rows":10,"total_bytes":100,"primary_key":"id","sorting_key":"id","partition_key":""}]}`)
		case strings.Contains(sql, "FROM system.columns"):
			_, _ = io.WriteString(w, `{"data":[{"database":"db","table":"events","name":"id"},{"database":"db","table":"events","name":"ts"}]}`)
		default:
			_, _ = io.WriteString(w, `{"data":[]}`)
		}
	}))
	t.Cleanup(server.Close)
	executor := &clickhouseExecutor{client: server.Client()}
	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "clickhouse.list_tables",
		Input:       map[string]any{"includeColumns": true, "includePrimaryKey": true, "includeViews": false},
		Credentials: `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`,
	})
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	if len(queries) != 2 {
		t.Fatalf("queries = %d", len(queries))
	}
	tables := out.(map[string]any)["tables"].([]any)
	table := tables[0].(map[string]any)
	if table["name"] != "events" || table["primaryKey"] != "id" || table["totalRows"] != int64(10) {
		t.Fatalf("table = %#v", table)
	}
	if columns := table["columns"].([]any); len(columns) != 2 || columns[0] != "id" {
		t.Fatalf("columns = %#v", columns)
	}
}

func TestClickhouseSchemaAndIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	tableFound := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sql := string(raw)
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "ClickHouse error text")
			return
		}
		switch {
		case strings.Contains(sql, "currentDatabase()"):
			_, _ = io.WriteString(w, `{"data":[{"database":"default","version":"24.1"}]}`)
		case strings.Contains(sql, "FROM system.databases WHERE name"):
			_, _ = io.WriteString(w, `{"data":[{"name":"default"}]}`)
		case strings.Contains(sql, "FROM system.tables") && strings.Contains(sql, "LIMIT 1"):
			if tableFound {
				_, _ = io.WriteString(w, `{"data":[{"database":"db","name":"events","engine":"MergeTree"}]}`)
			} else {
				_, _ = io.WriteString(w, `{"data":[]}`)
			}
		default:
			_, _ = io.WriteString(w, `{"data":[]}`)
		}
	}))
	t.Cleanup(server.Close)
	executor := &clickhouseExecutor{client: server.Client()}
	credentials := `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`

	identity, err := executor.QueryIdentity(devtoolsAllowPrivateContext(), credentials)
	if err != nil || identity != "clickhouse:"+server.URL+":user" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "clickhouse.get_table_schema", Input: map[string]any{"table": "events"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if err == nil || !strings.Contains(err.Error(), "table not found") {
		t.Fatalf("err = %v", err)
	}

	tableFound = true
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "clickhouse.get_table_schema", Input: map[string]any{"table": "events"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("table schema: %v", err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(devtoolsAllowPrivateContext(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "clickhouse.execute_query", Input: map[string]any{"query": "SELECT 1"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestClickhouseBaseURLPolicy(t *testing.T) {
	t.Parallel()
	executor := &clickhouseExecutor{}
	if _, err := executor.normalizeBaseURL(devtoolsBlockPrivateContext(), "http://127.0.0.1:8123"); err == nil {
		t.Fatal("private address must be rejected by default")
	}
	if _, err := executor.normalizeBaseURL(devtoolsBlockPrivateContext(), "http://localhost:8123"); err == nil {
		t.Fatal("loopback hostname must be rejected by default")
	}
	if got, err := executor.normalizeBaseURL(devtoolsAllowPrivateContext(), "http://127.0.0.1:8123/"); err != nil || got != "http://127.0.0.1:8123/" {
		t.Fatalf("normalize = %q, %v", got, err)
	}
	for _, bad := range []string{"", "ftp://example.com", "https://user:pass@example.com"} {
		if _, err := executor.normalizeBaseURL(devtoolsAllowPrivateContext(), bad); err == nil {
			t.Fatalf("%q: want error", bad)
		}
	}
}
