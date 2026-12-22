package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const livesessionTestCredentials = `{"apiKey":"secret"}`

func newLivesessionTestExecutor(t *testing.T, handler http.HandlerFunc) *LivesessionExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &LivesessionExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestLivesessionListSessions(t *testing.T) {
	t.Parallel()

	executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/sessions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		query := r.URL.Query()
		for name, want := range map[string]string{
			"page":       "1",
			"size":       "25",
			"email":      "user@example.com",
			"visitor_id": "v1",
			"tz":         "Asia/Taipei",
			"date_from":  "2026-01-01",
			"date_to":    "TODAY",
		} {
			if got := query.Get(name); got != want {
				t.Fatalf("%s = %q, want %q", name, got, want)
			}
		}
		_, _ = w.Write([]byte(`{
			"total": 2,
			"page": {"num": 1, "size": 25},
			"sessions": [
				{"id": "s1", "website_id": "w1", "session_url": "https://example.test/s1", "creation_timestamp": 123, "duration": 10, "device": "Desktop", "visitor": {"id": "v1"}},
				{"id": "s2", "creation_timestamp": null, "visitor": null}
			]
		}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "livesession.list_sessions",
		Credentials: livesessionTestCredentials,
		Input: map[string]any{
			"page":      float64(1),
			"size":      float64(25),
			"email":     "user@example.com",
			"visitorId": "v1",
			"timezone":  "Asia/Taipei",
			"dateFrom":  "2026-01-01",
			"dateTo":    "TODAY",
		},
	})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}

	record := out.(map[string]any)
	if record["total"] != 2 {
		t.Fatalf("total = %#v", record["total"])
	}
	page := record["page"].(map[string]any)
	if page["num"] != 1 || page["size"] != 25 {
		t.Fatalf("page = %#v", page)
	}
	sessions := record["sessions"].([]any)
	first := sessions[0].(map[string]any)
	if first["id"] != "s1" || first["websiteId"] != "w1" || first["sessionUrl"] != "https://example.test/s1" {
		t.Fatalf("first = %#v", first)
	}
	if first["creationTimestamp"] != 123 || first["duration"] != 10 || first["device"] != "Desktop" {
		t.Fatalf("first = %#v", first)
	}
	if visitor := first["visitor"].(map[string]any); visitor["id"] != "v1" {
		t.Fatalf("visitor = %#v", visitor)
	}
	second := sessions[1].(map[string]any)
	if second["creationTimestamp"] != nil || second["visitor"] != nil || second["websiteId"] != nil {
		t.Fatalf("second = %#v", second)
	}
	if _, ok := record["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", record["raw"])
	}
}

func TestLivesessionOmitsEmptyQuery(t *testing.T) {
	t.Parallel()

	executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Fatalf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"total":0,"page":{"num":0,"size":25},"sessions":[]}`))
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "livesession.list_sessions",
		Credentials: livesessionTestCredentials,
		Input:       map[string]any{"email": "  "},
	}); err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
}

func TestLivesessionInputValidation(t *testing.T) {
	t.Parallel()

	executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for name, input := range map[string]map[string]any{
		"page not integer": {"page": "1"},
		"size not integer": {"size": 1.5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "livesession.list_sessions",
				Credentials: livesessionTestCredentials,
				Input:       input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestLivesessionCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "livesession.list_sessions",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestLivesessionUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"error":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"error":{"message":"bad key"}}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusUnprocessableEntity, body: `{"message":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "livesession.list_sessions",
				Credentials: livesessionTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestLivesessionInvalidResponses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `not json`},
		{name: "non object", body: `[]`},
		{name: "missing page", body: `{"total":0,"sessions":[]}`},
		{name: "sessions not array", body: `{"total":0,"page":{"num":0,"size":1},"sessions":{}}`},
		{name: "negative total", body: `{"total":-1,"page":{"num":0,"size":1},"sessions":[]}`},
		{name: "bad page", body: `{"total":0,"page":{"num":"x","size":1},"sessions":[]}`},
		{name: "missing session id", body: `{"total":1,"page":{"num":0,"size":1},"sessions":[{}]}`},
		{name: "bad visitor", body: `{"total":1,"page":{"num":0,"size":1},"sessions":[{"id":"s","visitor":"x"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "livesession.list_sessions",
				Credentials: livesessionTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestLivesessionUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newLivesessionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "livesession.other"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
