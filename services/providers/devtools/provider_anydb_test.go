package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anydbTestCredentials = `{"apiKey":"test-key","userEmail":"user@example.com"}`

func newAnydbTestExecutor(t *testing.T, handler http.HandlerFunc) *anydbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAnydbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAnydbListTeams(t *testing.T) {
	t.Parallel()

	var path, apiKey, email string
	executor := newAnydbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey, email = r.URL.Path, r.Header.Get("x-anydb-api-key"), r.Header.Get("x-anydb-email")
		_, _ = io.WriteString(w, `{"status":"success","data":[{"teamid":"t1","name":"Team"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anydb.list_teams",
		Credentials: anydbTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_teams: %v", err)
	}
	if path != "/integrations/ext/listteams" || apiKey != "test-key" || email != "user@example.com" {
		t.Fatalf("request = %s key %q email %q", path, apiKey, email)
	}
	teams := out.(map[string]any)["teams"].([]any)
	if len(teams) != 1 || teams[0].(map[string]any)["teamid"] != "t1" {
		t.Fatalf("teams = %#v", teams)
	}
}

func TestAnydbListRecords(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newAnydbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"success","data":{"items":[{"adoid":"r1"}],"lastMarker":"m2","hasMore":true,"total":3}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anydb.list_records",
		Input: map[string]any{
			"teamid":   "t1",
			"adbid":    "d1",
			"pagesize": float64(2),
		},
		Credentials: anydbTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_records: %v", err)
	}
	if query["teamid"][0] != "t1" || query["adbid"][0] != "d1" || query["pagesize"][0] != "2" {
		t.Fatalf("query = %#v", query)
	}
	payload := out.(map[string]any)
	if payload["lastmarker"] != "m2" || payload["hasmore"] != true || payload["total"] != float64(3) {
		t.Fatalf("payload = %#v", payload)
	}
	if len(payload["items"].([]any)) != 1 {
		t.Fatalf("items = %#v", payload["items"])
	}
}

func TestAnydbCreateAndUpdateRecord(t *testing.T) {
	t.Parallel()

	var method, path string
	var body map[string]any
	executor := newAnydbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"status":"success","data":{"meta":{"adoid":"r1"}}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anydb.create_record",
		Input:       map[string]any{"teamid": "t1", "adbid": "d1", "name": "New"},
		Credentials: anydbTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_record: %v", err)
	}
	if method != http.MethodPost || path != "/integrations/ext/createrecord" || body["name"] != "New" {
		t.Fatalf("create request = %s %s body %#v", method, path, body)
	}
	if out.(map[string]any)["record"].(map[string]any)["meta"] == nil {
		t.Fatalf("create payload = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anydb.update_record",
		Input:       map[string]any{"meta": map[string]any{"adoid": "r1", "adbid": "d1", "teamid": "t1"}, "content": map[string]any{"A1": "x"}},
		Credentials: anydbTestCredentials,
	})
	if err != nil {
		t.Fatalf("update_record: %v", err)
	}
	if method != http.MethodPut || path != "/integrations/ext/updaterecord" {
		t.Fatalf("update request = %s %s", method, path)
	}
	if out.(map[string]any)["record"] == nil {
		t.Fatalf("update payload = %#v", out)
	}
}

func TestAnydbErrors(t *testing.T) {
	t.Parallel()

	var status int
	var envelope string
	executor := newAnydbTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, envelope)
	})

	for name, test := range map[string]struct {
		status   int
		envelope string
		code     string
	}{
		"unauthorized":     {http.StatusUnauthorized, `{"status":"error","message":"nope"}`, "provider_error"},
		"upstream failure": {http.StatusInternalServerError, `{"status":"error","message":"boom"}`, "provider_error"},
		"rate limited":     {http.StatusTooManyRequests, `{"status":"error","message":"slow down"}`, "rate_limited"},
		"business error":   {http.StatusOK, `{"status":"error","message":"bad request"}`, "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			status, envelope = test.status, test.envelope
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anydb.list_teams",
				Credentials: anydbTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAnydbInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAnydbTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"success","data":null}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anydb.update_record",
		Input:       map[string]any{"content": map[string]any{"A1": make(chan int)}},
		Credentials: anydbTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for name, credentials := range map[string]string{
		"missing":  ``,
		"no email": `{"apiKey":"test-key"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anydb.list_teams",
				Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		})
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anydb.unknown",
		Credentials: anydbTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
