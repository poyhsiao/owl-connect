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

const callrailTestCredentials = `{"apiKey":"secret"}`

func newCallrailTestExecutor(t *testing.T, handler http.HandlerFunc) *callrailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCallrailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCallrailListCallsQuery(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newCallrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/a/acc-1/calls.json" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != `Token token="secret"` {
			t.Errorf("Authorization = %q", got)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"page":2,"per_page":50,"total_pages":3,"total_records":120,"has_next_page":true,"next_page":"https://api.callrail.com/v3/a/acc-1/calls.json?page=3","calls":[{"id":"call-1","company_id":"co-1","answered":true,"duration":42,"source":"google"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callrail.list_calls", Credentials: callrailTestCredentials,
		Input: map[string]any{
			"accountId":          "acc-1",
			"companyId":          "co-1",
			"trackerId":          "tr-1",
			"startDate":          "2026-01-01",
			"endDate":            "2026-02-01",
			"fields":             []any{"milestones", "keywords_spotted"},
			"page":               float64(2),
			"perPage":            float64(50),
			"relativePagination": true,
		},
	})
	if err != nil {
		t.Fatalf("list_calls: %v", err)
	}
	for name, want := range map[string]string{
		"company_id": "co-1", "tracker_id": "tr-1", "start_date": "2026-01-01",
		"end_date": "2026-02-01", "fields": "milestones,keywords_spotted",
		"page": "2", "per_page": "50", "relative_pagination": "true",
	} {
		if got := query.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	result := out.(map[string]any)
	if result["page"] != float64(2) || result["perPage"] != float64(50) || result["totalRecords"] != float64(120) {
		t.Fatalf("pagination = %#v", result)
	}
	call := result["calls"].([]any)[0].(map[string]any)
	if call["id"] != "call-1" || call["answered"] != true || call["duration"] != float64(42) {
		t.Fatalf("call = %#v", call)
	}
}

func TestCallrailGetCall(t *testing.T) {
	t.Parallel()

	executor := newCallrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/a/acc-1/calls/call-9.json" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("fields"); got != "milestones" {
			t.Errorf("fields = %q", got)
		}
		_, _ = io.WriteString(w, `{"id":"call-9","customer_name":"Ada"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callrail.get_call", Credentials: callrailTestCredentials,
		Input: map[string]any{"accountId": "acc-1", "callId": "call-9", "fields": []any{"milestones"}},
	})
	if err != nil {
		t.Fatalf("get_call: %v", err)
	}
	call := out.(map[string]any)["call"].(map[string]any)
	if call["id"] != "call-9" || call["customerName"] != "Ada" {
		t.Fatalf("call = %#v", call)
	}
	if out.(map[string]any)["raw"].(map[string]any)["id"] != "call-9" {
		t.Fatalf("raw = %#v", out)
	}
}

func TestCallrailInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCallrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"list_companies missing account", "callrail.list_companies", nil},
		{"list_calls missing account", "callrail.list_calls", nil},
		{"get_call missing call", "callrail.get_call", map[string]any{"accountId": "acc-1"}},
		{"non-integer perPage", "callrail.list_accounts", map[string]any{"perPage": "50"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: callrailTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCallrailUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newCallrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"error":"upstream rejected"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "callrail.list_accounts", Credentials: callrailTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestCallrailCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCallrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "callrail.list_accounts", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
