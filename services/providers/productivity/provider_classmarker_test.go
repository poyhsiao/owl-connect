package productivity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

const classmarkerTestCredentials = `{"apiKey":"key","apiSecret":"secret"}`

var classmarkerTestNow = time.Unix(1700000000, 0)

func classmarkerTestExecutor(t *testing.T, handler http.HandlerFunc) *classmarkerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &classmarkerExecutor{client: server.Client(), baseURL: server.URL, now: func() time.Time { return classmarkerTestNow }}
}

func classmarkerExecute(executor *classmarkerExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func classmarkerRecentBody(path string) string {
	return `{"request_path":"` + path + `","server_timestamp":1700000000,"finished_after_timestamp_used":100,"groups":[{"group":{"group_id":1,"group_name":"G"}}],"tests":[{"test":{"test_id":2,"test_name":"T"}}],"results":[{"result":{"test_id":2,"first":"Ada","email":"ada@example.com","percentage":"88.5","passed":true,"monitor_events":{"browser_monitoring":"enabled","events":[{"timestamp":10,"event":"blur","seconds_away":3}]}}}],"num_results_available":1,"num_results_returned":1,"more_results_exist":false,"next_finished_after_timestamp":200}`
}

func TestClassmarkerRequests(t *testing.T) {
	t.Parallel()
	var requestedPath, query string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requestedPath, query = r.URL.Path, r.URL.RawQuery
		values := r.URL.Query()
		if values.Get("api_key") != "key" || values.Get("timestamp") != "1700000000" {
			t.Errorf("query = %s", query)
		}
		// SHA-256("key" + "secret" + "1700000000").
		if values.Get("signature") != "278d74471a3b5267e27221967122169ad26fac349e0fb6a94779cdf050a0d038" {
			t.Errorf("signature = %s", values.Get("signature"))
		}
		switch r.URL.Path {
		case "/v1.json":
			_, _ = w.Write([]byte(`{"request_path":"/v1.json","server_timestamp":1700000000,"groups":[{"group":{"group_id":1,"group_name":"G","assigned_tests":[{"test":{"test_id":2,"test_name":"T"}}]}}],"links":[{"link":{"link_id":3,"link_name":"L","assigned_tests":[]}}]}`))
		case "/v1/groups/recent_results.json", "/v1/links/recent_results.json", "/v1/groups/1/tests/2/recent_results.json", "/v1/links/3/tests/2/recent_results.json":
			_, _ = w.Write([]byte(classmarkerRecentBody(r.URL.Path)))
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	})
	executor := &classmarkerExecutor{client: server.Client(), baseURL: server.URL, now: func() time.Time { return classmarkerTestNow }}

	out, err := classmarkerExecute(executor, "classmarker.list_groups_links_and_tests", nil, classmarkerTestCredentials)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	catalog := out.(map[string]any)
	if catalog["requestPath"] != "/v1.json" || len(catalog["groups"].([]any)) != 1 || len(catalog["links"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	for _, requestPath := range []string{"/v1/groups/recent_results.json", "/v1/links/recent_results.json", "/v1/groups/1/tests/2/recent_results.json", "/v1/links/3/tests/2/recent_results.json"} {
		action := map[string]string{
			"/v1/groups/recent_results.json":           "classmarker.list_recent_group_results",
			"/v1/links/recent_results.json":            "classmarker.list_recent_link_results",
			"/v1/groups/1/tests/2/recent_results.json": "classmarker.list_recent_results_for_group_test",
			"/v1/links/3/tests/2/recent_results.json":  "classmarker.list_recent_results_for_link_test",
		}[requestPath]
		input := map[string]any{"finishedAfterTimestamp": 100, "limit": 10}
		if action == "classmarker.list_recent_results_for_group_test" {
			input["groupId"] = 1
			input["testId"] = 2
		}
		if action == "classmarker.list_recent_results_for_link_test" {
			input["linkId"] = 3
			input["testId"] = 2
		}
		out, err := classmarkerExecute(executor, action, input, classmarkerTestCredentials)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if requestedPath != requestPath {
			t.Fatalf("path = %s, want %s", requestedPath, requestPath)
		}
		results := out.(map[string]any)
		if results["finishedAfterTimestampUsed"] != 100 || results["moreResultsExist"] != false {
			t.Fatalf("out = %#v", out)
		}
		result := results["results"].([]any)[0].(map[string]any)
		if result["percentage"] != 88.5 || result["passed"] != true || result["monitorEvents"].(map[string]any)["totalEventCount"] != nil {
			t.Fatalf("result = %#v", result)
		}
	}
}

func TestClassmarkerInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &classmarkerExecutor{client: http.DefaultClient, baseURL: "https://api.classmarker.com", now: time.Now}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing limit", action: "classmarker.list_recent_group_results", input: map[string]any{"finishedAfterTimestamp": 1}},
		{name: "zero timestamp", action: "classmarker.list_recent_group_results", input: map[string]any{"finishedAfterTimestamp": 0, "limit": 1}},
		{name: "missing group", action: "classmarker.list_recent_results_for_group_test", input: map[string]any{"testId": 2, "finishedAfterTimestamp": 1, "limit": 1}},
		{name: "missing link", action: "classmarker.list_recent_results_for_link_test", input: map[string]any{"finishedAfterTimestamp": 1, "limit": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := classmarkerExecute(executor, tc.action, tc.input, classmarkerTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestClassmarkerUpstreamErrors(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"status":"error","error":{"code":"serverError","message":"boom"}}`))
	})
	executor := &classmarkerExecutor{client: server.Client(), baseURL: server.URL, now: time.Now}
	_, err := classmarkerExecute(executor, "classmarker.list_recent_group_results", map[string]any{"finishedAfterTimestamp": 1, "limit": 1}, classmarkerTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	limited := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","request_path":"v1","server_timestamp":1339857211,"error":{"error_code":"rateLimitExceeded","error_message":"slow down","next_request_after":1339859100}}`))
	})
	executor = &classmarkerExecutor{client: limited.Client(), baseURL: limited.URL, now: time.Now}
	for range 20 {
		_, err = classmarkerExecute(executor, "classmarker.list_recent_group_results", map[string]any{"finishedAfterTimestamp": 1, "limit": 1}, classmarkerTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
		if !strings.Contains(err.Error(), "slow down") {
			t.Fatalf("error = %v, want documented error_message", err)
		}
	}

	flat := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","apiKeyAuthFail":"Access denied"}`))
	})
	executor = &classmarkerExecutor{client: flat.Client(), baseURL: flat.URL, now: time.Now}
	for range 20 {
		_, err = classmarkerExecute(executor, "classmarker.list_recent_group_results", map[string]any{"finishedAfterTimestamp": 1, "limit": 1}, classmarkerTestCredentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestClassmarkerCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &classmarkerExecutor{client: http.DefaultClient, baseURL: "https://api.classmarker.com", now: time.Now}

	for _, credentials := range []string{"", `{"apiSecret":"secret"}`, `{"apiKey":"key"}`, `not-json`} {
		_, err := classmarkerExecute(executor, "classmarker.list_groups_links_and_tests", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

type classmarkerRoundTripFunc func(*http.Request) (*http.Response, error)

func (f classmarkerRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestClassmarkerRedactsSignatureFromTransportErrors(t *testing.T) {
	t.Parallel()

	const signature = "278d74471a3b5267e27221967122169ad26fac349e0fb6a94779cdf050a0d038"
	executor := &classmarkerExecutor{
		client: &http.Client{Transport: classmarkerRoundTripFunc(func(request *http.Request) (*http.Response, error) {
			return nil, errors.New("transport failed for " + request.URL.String())
		})},
		baseURL: "https://api.classmarker.com",
		now:     func() time.Time { return classmarkerTestNow },
	}

	for _, action := range []string{"classmarker.list_groups_links_and_tests", "classmarker.list_recent_group_results"} {
		_, err := classmarkerExecute(executor, action, map[string]any{"finishedAfterTimestamp": 1, "limit": 1}, classmarkerTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
		if err == nil || strings.Contains(err.Error(), signature) || strings.Contains(err.Error(), "api_key=key") || strings.Count(err.Error(), "[REDACTED]") < 2 {
			t.Fatalf("%s error = %v", action, err)
		}
	}
}

func TestClassmarkerInvalidResponse(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"request_path":"/v1.json","server_timestamp":1,"groups":"nope","links":[]}`))
	})
	executor := &classmarkerExecutor{client: server.Client(), baseURL: server.URL, now: time.Now}

	_, err := classmarkerExecute(executor, "classmarker.list_groups_links_and_tests", nil, classmarkerTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
