package devtools

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const (
	datalustTestAccept = "application/vnd.datalust.seq.v14+json"
	datalustTestCLEF   = "application/vnd.serilog.clef"
)

func datalustTestCreds(baseURL string) string {
	return `{"apiKey":"seq-secret","baseUrl":"` + baseURL + `"}`
}

func newDatalustTestExecutor(t *testing.T, handler http.HandlerFunc) *datalustExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatalustExecutor()
	executor.client = server.Client()
	executor.serverURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	executor.resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}

	return executor
}

func TestDatalustEventsAndQueries(t *testing.T) {
	t.Parallel()

	var gotPaths []string
	var gotContentType string
	var gotQuery url.Values
	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.Method+" "+r.URL.Path)
		gotQuery = r.URL.Query()
		gotContentType = r.Header.Get("Content-Type")
		if r.Header.Get("X-Seq-ApiKey") != "seq-secret" || r.Header.Get("Accept") != datalustTestAccept {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/api/events/signal":
			_, _ = io.WriteString(w, `{"Events":[{"Id":"e1","Timestamp":"2026-01-01T00:00:00Z","Properties":[{"Name":"A","Value":1}]}],"Statistics":{"Total":1}}`)
		case "/api/events/e1":
			_, _ = io.WriteString(w, `{"Id":"e1","Timestamp":"2026-01-01T00:00:00Z"}`)
		case "/api/data":
			_, _ = io.WriteString(w, `{"Columns":["count"],"Rows":[[3]],"Statistics":{}}`)
		case "/ingest/clef":
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	// search_events
	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "datalust.search_events",
		Input:       map[string]any{"count": float64(5), "filter": "@Level = 'Error'", "variables": map[string]any{"a": 1}},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil {
		t.Fatalf("search_events: %v", err)
	}
	payload := out.(map[string]any)
	events := payload["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["id"] != "e1" || gotQuery.Get("count") != "5" {
		t.Fatalf("search_events = %#v query=%v", out, gotQuery)
	}

	// get_event
	out, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.get_event", Input: map[string]any{"eventId": "e1"},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil || out.(map[string]any)["event"] == nil {
		t.Fatalf("get_event = %#v, %v", out, err)
	}

	// execute_query
	out, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.execute_query", Input: map[string]any{"query": "select count(*)"},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil {
		t.Fatalf("execute_query: %v", err)
	}
	if gotQuery.Get("q") != "select count(*)" || out.(map[string]any)["columns"] == nil {
		t.Fatalf("execute_query = %#v query=%v", out, gotQuery)
	}

	// ingest_event
	out, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "datalust.ingest_event",
		Input:       map[string]any{"timestamp": "2026-01-01T00:00:00Z", "message": "hello", "properties": map[string]any{"User": "ada"}},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil || out.(map[string]any)["accepted"] != true {
		t.Fatalf("ingest_event = %#v, %v", out, err)
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q", gotContentType)
	}

	// ingest_events
	out, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.ingest_events",
		Input: map[string]any{"events": []any{
			map[string]any{"timestamp": "2026-01-01T00:00:00Z", "message": "a"},
			map[string]any{"timestamp": "2026-01-01T00:00:01Z", "message": "b"},
		}},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil || out.(map[string]any)["eventCount"] != 2 {
		t.Fatalf("ingest_events = %#v, %v", out, err)
	}
	if gotContentType != datalustTestCLEF {
		t.Errorf("content-type = %q", gotContentType)
	}
	if len(gotPaths) != 5 {
		t.Errorf("paths = %v", gotPaths)
	}
}

func TestDatalustSignalsAndSavedQueries(t *testing.T) {
	t.Parallel()

	var requests []string
	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/api/signals", "/api/sqlqueries":
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `[{"Id":"s1","Title":"Errors","Sql":"select 1","IsProtected":false}]`)
				return
			}
			_, _ = io.WriteString(w, `{"Id":"s2","Title":"New","Sql":"select 2","IsProtected":false}`)
		case "/api/signals/template", "/api/sqlqueries/template":
			_, _ = io.WriteString(w, `{"Title":"Template"}`)
		case "/api/signals/s1", "/api/sqlqueries/q1":
			switch r.Method {
			case http.MethodGet:
				_, _ = io.WriteString(w, `{"Id":"s1","Title":"Errors","Sql":"select 1","IsProtected":false}`)
			case http.MethodPut, http.MethodDelete:
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	creds := func() string { return datalustTestCreds(executor.serverURL) }

	cases := []struct {
		action, input, wantField string
	}{
		{"datalust.list_signals", `{}`, "signals"},
		{"datalust.get_signal", `{"signalId":"s1"}`, "signal"},
		{"datalust.create_signal", `{"title":"New","grouping":"Explicit"}`, "signal"},
		{"datalust.update_signal", `{"signalId":"s1","title":"Updated"}`, "updated"},
		{"datalust.delete_signal", `{"signalId":"s1"}`, "deleted"},
		{"datalust.list_saved_queries", `{}`, "savedQueries"},
		{"datalust.get_saved_query", `{"queryId":"q1"}`, "savedQuery"},
		{"datalust.create_saved_query", `{"title":"New","sql":"select 1"}`, "savedQuery"},
		{"datalust.update_saved_query", `{"queryId":"q1","sql":"select 2"}`, "updated"},
		{"datalust.delete_saved_query", `{"queryId":"q1"}`, "deleted"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var input map[string]any
			_ = json.Unmarshal([]byte(tc.input), &input)
			out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
				ActionID: tc.action, Input: input, Credentials: creds(),
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("%s payload = %#v", tc.action, out)
			}
		})
	}
	if len(requests) < 10 {
		t.Errorf("too few requests: %v", requests)
	}
}

func TestDatalustValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"Error":"denied seq-secret"}`)
	})
	creds := datalustTestCreds(executor.serverURL)

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"datalust.execute_query", map[string]any{}},
		{"datalust.ingest_event", map[string]any{"message": "no timestamp"}},
		{"datalust.ingest_event", map[string]any{"timestamp": "2026-01-01", "properties": map[string]any{"@t": "x"}}},
		{"datalust.ingest_events", map[string]any{"events": []any{}}},
		{"datalust.get_saved_query", map[string]any{}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: creds,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.list_signals", Credentials: `{"apiKey":"seq-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.list_signals", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.unknown", Credentials: creds,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.list_signals", Credentials: creds,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "seq-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	templateExecutor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"Title":"Template"}`)
	})
	_, err = templateExecutor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.create_signal", Input: map[string]any{"title": "x", "grouping": "Invalid"},
		Credentials: datalustTestCreds(templateExecutor.serverURL),
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	strict := NewDatalustExecutor()
	for _, baseURL := range []string{"http://seq.example.com", "https://seq.example.com/prefix", "https://user:pass@seq.example.com", "https://127.0.0.1"} {
		_, err := strict.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: "datalust.list_signals", Credentials: datalustTestCreds(baseURL),
		})
		if err == nil {
			t.Errorf("expected baseUrl rejection for %q", baseURL)
		}
	}
}

func TestDatalustQueryIdentity(t *testing.T) {
	t.Parallel()

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/signals" || r.Header.Get("X-Seq-ApiKey") != "seq-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"Error":"invalid seq-secret"}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	if _, err := executor.QueryIdentity(devtoolsAllowPrivateContext(), datalustTestCreds(executor.serverURL)); err != nil {
		t.Fatalf("QueryIdentity: %v", err)
	}
	_, err := executor.QueryIdentity(devtoolsAllowPrivateContext(), `{"apiKey":"bad","baseUrl":"`+executor.serverURL+`"}`)
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}

func TestDatalustPrivateNetworkExclusions(t *testing.T) {
	t.Parallel()

	executor := NewDatalustExecutor()
	for _, host := range []string{"127.0.0.1", "::1", "localhost", "169.254.169.254", "metadata.google.internal", "fd00:ec2::254"} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: "datalust.list_signals", Credentials: datalustTestCreds("https://" + host),
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	if err := providers.CheckProviderTarget("10.0.0.5", true); err != nil {
		t.Errorf("private RFC1918 target should be permitted with opt-in: %v", err)
	}
	if err := providers.CheckProviderTarget("10.0.0.5", false); err == nil {
		t.Error("private RFC1918 target should be blocked without opt-in")
	}
}

func TestDatalustRedirectDestinationPolicy(t *testing.T) {
	t.Parallel()

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.list_signals", Credentials: datalustTestCreds(executor.serverURL),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestDatalustQueryResultDefaults(t *testing.T) {
	t.Parallel()

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.execute_query", Input: map[string]any{"query": "SELECT 1"},
		Credentials: datalustTestCreds(executor.serverURL),
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := out.(map[string]any)
	for _, key := range []string{"columns", "rows", "slices", "series", "reasons"} {
		if items, ok := payload[key].([]any); !ok || len(items) != 0 {
			t.Errorf("%s = %#v, want empty array", key, payload[key])
		}
	}
	for _, key := range []string{"variables", "statistics", "raw"} {
		if object, ok := payload[key].(map[string]any); !ok || object == nil {
			t.Errorf("%s = %#v, want empty object", key, payload[key])
		}
	}
}

func TestDatalustNonObjectTemplates(t *testing.T) {
	t.Parallel()

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `null`)
	})
	for _, action := range []string{"datalust.create_signal", "datalust.create_saved_query"} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"title": "x"},
			Credentials: datalustTestCreds(executor.serverURL),
		})
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestDatalustRedirectDoesNotForwardAPIKey(t *testing.T) {
	t.Parallel()

	var leaked atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(datalustAPIKeyHeader) != "" {
			leaked.Add(1)
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(target.Close)

	executor := newDatalustTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(target.URL, "127.0.0.1", "localhost", 1)+"/api/signals", http.StatusFound)
	})
	if _, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "datalust.list_signals", Credentials: datalustTestCreds(executor.serverURL),
	}); err != nil {
		t.Fatalf("cross-origin redirect failed: %v", err)
	}
	if leaked.Load() != 0 {
		t.Fatal("redirect forwarded the API key to another origin")
	}
}
