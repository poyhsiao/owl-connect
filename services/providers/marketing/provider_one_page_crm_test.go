package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const onePageCrmTestCredentials = `{"userId":"user","apiKey":"key"}`

func onePageCrmBasicAuth(user, key string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+key))
}

func onePageCrmDecode(t *testing.T, raw []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}

	return value
}

func TestOnePageCrmActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		path     string
		query    map[string]string
		body     map[string]any
		response string
		want     map[string]any
	}{
		{
			name:   "list contacts",
			action: "one_page_crm.list_contacts",
			input: map[string]any{
				"page":     float64(2),
				"perPage":  float64(50),
				"search":   " acme ",
				"ownerId":  "u1",
				"tag":      "vip",
				"filterId": "f1",
				"sortBy":   "name",
				"order":    "desc",
			},
			method: http.MethodGet,
			path:   "/api/v3/contacts",
			query: map[string]string{
				"page":      "2",
				"per_page":  "50",
				"search":    "acme",
				"owner_id":  "u1",
				"tag":       "vip",
				"filter_id": "f1",
				"sort_by":   "name",
				"order":     "desc",
			},
			response: `{"data":{"contacts":[{"contact":{"id":"c1","first_name":"A"}},{"id":"c2"}],"total_count":2,"page":2,"per_page":50,"max_page":1},"status":200}`,
			want: map[string]any{
				"contacts": []any{
					map[string]any{"id": "c1", "first_name": "A"},
					map[string]any{"id": "c2"},
				},
				"totalCount": 2,
				"page":       2,
				"perPage":    50,
				"maxPage":    1,
			},
		},
		{
			name:     "list contacts drops non integer pagination",
			action:   "one_page_crm.list_contacts",
			input:    map[string]any{"page": 1.5, "perPage": "10"},
			method:   http.MethodGet,
			path:     "/api/v3/contacts",
			response: `{"data":{"contacts":[]}}`,
			want:     map[string]any{"contacts": []any{}},
		},
		{
			name:     "get contact",
			action:   "one_page_crm.get_contact",
			input:    map[string]any{"contactId": "c 1"},
			method:   http.MethodGet,
			path:     "/api/v3/contacts/c%201",
			response: `{"data":{"contact":{"id":"c1","last_name":"B"}}}`,
			want: map[string]any{
				"contact": map[string]any{"id": "c1", "last_name": "B"},
			},
		},
		{
			name:   "create contact",
			action: "one_page_crm.create_contact",
			input: map[string]any{
				"title":        "Mr",
				"firstName":    "Ada",
				"lastName":     "Lovelace",
				"jobTitle":     "Engineer",
				"starred":      true,
				"companyId":    "co1",
				"companyName":  "ACME",
				"urls":         []any{map[string]any{"type": "website", "value": "https://example.com"}},
				"phones":       []any{map[string]any{"type": "work", "value": "+1"}},
				"emails":       []any{map[string]any{"type": "work", "value": "ada@example.com"}},
				"statusId":     "s1",
				"tags":         []any{"math", "code"},
				"leadSourceId": "l1",
				"background":   "notes",
				"ownerId":      "o1",
			},
			method:   http.MethodPost,
			path:     "/api/v3/contacts",
			response: `{"data":{"contact":{"id":"new"}}}`,
			body: map[string]any{
				"title":          "Mr",
				"first_name":     "Ada",
				"last_name":      "Lovelace",
				"job_title":      "Engineer",
				"starred":        true,
				"company_id":     "co1",
				"company_name":   "ACME",
				"urls":           []any{map[string]any{"type": "website", "value": "https://example.com"}},
				"phones":         []any{map[string]any{"type": "work", "value": "+1"}},
				"emails":         []any{map[string]any{"type": "work", "value": "ada@example.com"}},
				"status_id":      "s1",
				"tags":           []any{"math", "code"},
				"lead_source_id": "l1",
				"background":     "notes",
				"owner_id":       "o1",
			},
			want: map[string]any{"contact": map[string]any{"id": "new"}},
		},
		{
			name:   "list deals",
			action: "one_page_crm.list_deals",
			input: map[string]any{
				"page":      float64(1),
				"perPage":   float64(100),
				"search":    "big",
				"status":    "pending",
				"stage":     float64(20),
				"ownerId":   "u1",
				"contactId": "c1",
				"companyId": "co1",
				"tag":       "hot",
				"filterId":  "f1",
				"sortBy":    "date",
				"order":     "asc",
			},
			method: http.MethodGet,
			path:   "/api/v3/deals",
			query: map[string]string{
				"page":       "1",
				"per_page":   "100",
				"search":     "big",
				"status":     "pending",
				"stage":      "20",
				"owner_id":   "u1",
				"contact_id": "c1",
				"company_id": "co1",
				"tag":        "hot",
				"filter_id":  "f1",
				"sort_by":    "date",
				"order":      "asc",
			},
			response: `{"data":{"deals":[{"deal":{"id":"d1"}}]}}`,
			want: map[string]any{
				"deals": []any{map[string]any{"id": "d1"}},
			},
		},
		{
			name:     "get deal",
			action:   "one_page_crm.get_deal",
			input:    map[string]any{"dealId": "d1"},
			method:   http.MethodGet,
			path:     "/api/v3/deals/d1",
			response: `{"data":{"deal":{"id":"d1","name":"Big"}}}`,
			want:     map[string]any{"deal": map[string]any{"id": "d1", "name": "Big"}},
		},
		{
			name:   "create deal",
			action: "one_page_crm.create_deal",
			input: map[string]any{
				"contactId":            "c1",
				"ownerId":              "o1",
				"pipelineId":           "p1",
				"salesPipelineId":      "sp1",
				"name":                 "Big deal",
				"text":                 "notes",
				"stage":                float64(50),
				"status":               "won",
				"expectedCloseDate":    "2026-01-02",
				"closeDate":            "2026-01-03",
				"date":                 "2026-01-01",
				"amount":               float64(1000),
				"months":               float64(12),
				"cost":                 float64(100),
				"commissionBase":       "margin",
				"commissionType":       "percentage",
				"commission":           float64(10),
				"commissionPercentage": float64(5),
			},
			method:   http.MethodPost,
			path:     "/api/v3/deals",
			response: `{"data":{"deal":{"id":"new-deal"}}}`,
			body: map[string]any{
				"contact_id":            "c1",
				"owner_id":              "o1",
				"pipeline_id":           "p1",
				"sales_pipeline_id":     "sp1",
				"name":                  "Big deal",
				"text":                  "notes",
				"stage":                 float64(50),
				"status":                "won",
				"expected_close_date":   "2026-01-02",
				"close_date":            "2026-01-03",
				"date":                  "2026-01-01",
				"amount":                float64(1000),
				"months":                float64(12),
				"cost":                  float64(100),
				"commission_base":       "margin",
				"commission_type":       "percentage",
				"commission":            float64(10),
				"commission_percentage": float64(5),
			},
			want: map[string]any{"deal": map[string]any{"id": "new-deal"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var gotBody []byte
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method {
					t.Errorf("method = %s, want %s", r.Method, tc.method)
				}
				if got := r.URL.EscapedPath(); got != tc.path {
					t.Errorf("path = %q, want %q", got, tc.path)
				}
				if len(r.URL.Query()) != len(tc.query) {
					t.Errorf("query = %v, want %v", r.URL.Query(), tc.query)
				}
				for name, want := range tc.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if got, want := r.Header.Get("authorization"), onePageCrmBasicAuth("user", "key"); got != want {
					t.Errorf("authorization = %q, want %q", got, want)
				}
				if got := r.Header.Get("accept"); got != "application/json" {
					t.Errorf("accept = %q", got)
				}
				if got := r.Header.Get("user-agent"); got != providers.ProviderUserAgent {
					t.Errorf("user-agent = %q", got)
				}
				if tc.body == nil {
					if got := r.Header.Get("content-type"); got != "" {
						t.Errorf("content-type = %q, want none", got)
					}
				} else if got := r.Header.Get("content-type"); got != "application/json" {
					t.Errorf("content-type = %q", got)
				}
				gotBody, _ = io.ReadAll(r.Body)
				_, _ = io.WriteString(w, tc.response)
			})
			executor := &onePageCrmExecutor{client: server.Client(), baseURL: server.URL + "/api/v3"}

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Input:       tc.input,
				Credentials: onePageCrmTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}

			if tc.body == nil {
				if len(gotBody) != 0 {
					t.Errorf("body = %q, want none", gotBody)
				}
			} else if got := onePageCrmDecode(t, gotBody); !reflect.DeepEqual(got, tc.body) {
				t.Errorf("body = %#v, want %#v", got, tc.body)
			}

			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("out = %#v", out)
			}
			if raw, ok := result["raw"]; !ok || !reflect.DeepEqual(raw, onePageCrmDecode(t, []byte(tc.response))) {
				t.Errorf("raw = %#v", result["raw"])
			}
			delete(result, "raw")
			if !reflect.DeepEqual(result, tc.want) {
				t.Errorf("out = %#v, want %#v", result, tc.want)
			}
		})
	}
}

func TestOnePageCrmErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	payload := ``
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, payload)
	})
	executor := &onePageCrmExecutor{client: server.Client(), baseURL: server.URL}
	request := contract.ExecuteRequest{
		ActionID:    "one_page_crm.list_contacts",
		Input:       map[string]any{},
		Credentials: onePageCrmTestCredentials,
	}

	for _, tc := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status, payload = tc.status, `{"error":{"message":"boom"}}`
		_, err := executor.Execute(context.Background(), request)
		providertest.AssertRuntimeCode(t, err, tc.code)
		if err == nil || err.Error() != "boom" {
			t.Errorf("status %d error = %v, want the upstream message", tc.status, err)
		}
	}

	status, payload = http.StatusOK, `{"data":{"contacts":"nope"}}`
	_, err := executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `{"data":{"contacts":[{"contact":"nope"}]}}`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `{"data":{"contacts":[],"total_count":"many"}}`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestOnePageCrmIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got, want := r.Header.Get("authorization"), onePageCrmBasicAuth("user", "key"); got != want {
			t.Errorf("authorization = %q, want %q", got, want)
		}
		w.WriteHeader(status)
		if status != http.StatusOK {
			return
		}
		_, _ = io.WriteString(w, `{"data":{"users":[{"user":{"id":"other"}},{"user":{"id":"user","email":"u@example.com"}}]}}`)
	})
	executor := &onePageCrmExecutor{client: server.Client(), baseURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), onePageCrmTestCredentials)
	if err != nil || identity != "one_page_crm:user" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), onePageCrmTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.QueryIdentity(context.Background(), onePageCrmTestCredentials)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestOnePageCrmValidatesInputAndCredential(t *testing.T) {
	t.Parallel()
	executor := NewOnePageCrmExecutor()

	for _, tc := range []struct {
		name        string
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{"missing contact id", "one_page_crm.get_contact", map[string]any{}, onePageCrmTestCredentials, "invalid_input"},
		{"blank contact id", "one_page_crm.get_contact", map[string]any{"contactId": "  "}, onePageCrmTestCredentials, "invalid_input"},
		{"missing deal id", "one_page_crm.get_deal", map[string]any{}, onePageCrmTestCredentials, "invalid_input"},
		{"unknown action", "one_page_crm.nope", map[string]any{}, onePageCrmTestCredentials, "action_not_found"},
		{"empty credential", "one_page_crm.list_contacts", map[string]any{}, "", "connection_credential_invalid"},
		{"non json credential", "one_page_crm.list_contacts", map[string]any{}, "nope", "connection_credential_invalid"},
		{"missing user id", "one_page_crm.list_contacts", map[string]any{}, `{"apiKey":"key"}`, "connection_credential_invalid"},
		{"missing api key", "one_page_crm.list_contacts", map[string]any{}, `{"userId":"user"}`, "connection_credential_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Input:       tc.input,
				Credentials: tc.credentials,
			})
			providertest.AssertRuntimeCode(t, err, tc.code)
		})
	}
}

func TestOnePageCrmProxy(t *testing.T) {
	t.Parallel()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	var gotBody []byte
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/contacts" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("page"); got != "2" {
			t.Errorf("page = %q", got)
		}
		if got, want := r.Header.Get("authorization"), onePageCrmBasicAuth("user", "key"); got != want {
			t.Errorf("authorization = %q, want %q", got, want)
		}
		if got := r.Header.Get("user-agent"); got != providers.ProviderUserAgent {
			t.Errorf("user-agent = %q", got)
		}
		if got := r.Header.Get("x-test"); got != "yes" {
			t.Errorf("x-test = %q", got)
		}
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewOnePageCrmProxy()
	proxy.executor = &onePageCrmExecutor{client: server.Client(), baseURL: strings.Replace(server.URL, "127.0.0.1", "localhost", 1)}
	proxy.forward.Resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}

	response, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Service:     "one_page_crm",
		Method:      http.MethodPost,
		Path:        "/contacts",
		Query:       map[string][]string{"page": {"2"}},
		Headers:     map[string][]string{"x-test": {"yes"}, "authorization": {"ignored"}},
		Body:        []byte(`{"first_name":"Ada"}`),
		ContentType: "application/json",
		Credentials: onePageCrmTestCredentials,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if response.Status != http.StatusOK || string(response.Body) != `{"ok":true}` {
		t.Fatalf("response = %#v", response)
	}
	if got := onePageCrmDecode(t, gotBody); !reflect.DeepEqual(got, map[string]any{"first_name": "Ada"}) {
		t.Errorf("body = %#v", got)
	}

	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Method: http.MethodGet, Path: "/contacts", Credentials: `{"apiKey":"key"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Method: http.MethodGet, Path: "contacts", Credentials: onePageCrmTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
