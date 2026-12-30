package marketing

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func marketingPrivateTestContext() context.Context {
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
	return contract.WithEgressResolve(ctx, providertest.PublicResolve)
}

func newBenchmarkEmailTestExecutor(t *testing.T, handler http.HandlerFunc) (*benchmarkEmailExecutor, string) {
	t.Helper()

	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	executor := NewBenchmarkEmailExecutor()
	executor.client = server.Client()

	return executor, server.URL
}

func benchmarkEmailTestCredentials(baseURL string) string {
	return fmt.Sprintf(`{"apiKey":"secret","baseUrl":%q}`, baseURL)
}

func TestBenchmarkEmailActions(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor, baseURL := newBenchmarkEmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		gotQuery = r.URL.Query()
		switch gotQuery.Get("method") {
		case "clientGetPlanInfo":
			_, _ = io.WriteString(w, `{"FreePlan":0,"Limit":100}`)
		case "listGetFilteredContacts":
			_, _ = io.WriteString(w, `{"Status":"1","Count":1,"Data":[{"Email":"ada@example.com"}]}`)
		case "listGetContactDetails":
			_, _ = io.WriteString(w, `{"Status":"1","Data":{"Email":"ada@example.com"}}`)
		case "listGet":
			_, _ = io.WriteString(w, `{"Status":"1","Data":{"TotalContacts":3}}`)
		default:
			t.Errorf("unexpected method %q", gotQuery.Get("method"))
		}
	})
	credentials := benchmarkEmailTestCredentials(baseURL)

	summary, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_account_summary", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_account_summary: %v", err)
	}
	if gotQuery.Get("token") != "secret" || gotQuery.Get("output") != "json" {
		t.Fatalf("auth query = %#v", gotQuery)
	}
	if summary.(map[string]any)["Limit"] != float64(100) {
		t.Fatalf("summary = %#v", summary)
	}

	contacts, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_contacts_in_list", Credentials: credentials,
		Input: map[string]any{
			"list_id": "list-1", "language": "en", "filter": "2", "order_by": "email",
			"sort_order": "asc", "page_size": float64(10), "page_number": float64(2),
			"search_type": "1", "search_field": "email", "search_filter": "ada",
		},
	})
	if err != nil {
		t.Fatalf("get_contacts_in_list: %v", err)
	}
	for name, want := range map[string]string{
		"listID": "list-1", "language": "en", "filter": "2", "orderBy": "email",
		"sortOrder": "asc", "pageSize": "10", "pageNumber": "2", "searchType": "1",
		"searchField": "email", "searchFilter": "ada",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	if contacts.(map[string]any)["Count"] != float64(1) {
		t.Fatalf("contacts = %#v", contacts)
	}

	details, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_contact_details", Credentials: credentials,
		Input: map[string]any{"list_id": "list-1", "email": "ada@example.com"},
	})
	if err != nil || details.(map[string]any)["Data"].(map[string]any)["Email"] != "ada@example.com" {
		t.Fatalf("get_contact_details = %#v, %v", details, err)
	}

	listSummary, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_contact_list_summary", Credentials: credentials,
		Input: map[string]any{"list_id": "list-1"},
	})
	if err != nil || listSummary.(map[string]any)["Data"].(map[string]any)["TotalContacts"] != float64(3) {
		t.Fatalf("get_contact_list_summary = %#v, %v", listSummary, err)
	}
}

func TestBenchmarkEmailInputErrors(t *testing.T) {
	t.Parallel()

	executor, baseURL := newBenchmarkEmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	credentials := benchmarkEmailTestCredentials(baseURL)
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"contacts missing list", "benchmark_email.get_contacts_in_list", nil},
		{"details missing email", "benchmark_email.get_contact_details", map[string]any{"list_id": "list-1"}},
		{"summary missing list", "benchmark_email.get_contact_list_summary", nil},
		{"non-integer page size", "benchmark_email.get_contacts_in_list", map[string]any{"list_id": "list-1", "page_size": "10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBenchmarkEmailUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"error":"bad token"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"Error":"bad list"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor, baseURL := newBenchmarkEmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
				ActionID: "benchmark_email.get_account_summary", Credentials: benchmarkEmailTestCredentials(baseURL),
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBenchmarkEmailStatusMinusOne(t *testing.T) {
	t.Parallel()

	executor, baseURL := newBenchmarkEmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"Status":"-1","Error":"invalid method"}`)
	})
	_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_account_summary", Credentials: benchmarkEmailTestCredentials(baseURL),
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestBenchmarkEmailCredentialErrors(t *testing.T) {
	t.Parallel()

	executor, baseURL := newBenchmarkEmailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{
		"",
		"not json",
		`{"apiKey":" "}`,
		`{"apiKey":"secret"}`,
		`{"apiKey":"secret","baseUrl":"http://example.com"}`,
		`{"apiKey":"secret","baseUrl":"not a url"}`,
	} {
		_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
			ActionID: "benchmark_email.get_account_summary", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false}), contract.ExecuteRequest{
		ActionID: "benchmark_email.get_account_summary", Credentials: benchmarkEmailTestCredentials(baseURL),
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestBenchmarkEmailUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBenchmarkEmailExecutor()
	_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{ActionID: "benchmark_email.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
