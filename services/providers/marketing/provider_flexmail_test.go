package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/services/contract"
	"app/services/providers/providertest"
)

const (
	flexmailTestCredentials   = `{"accountId":"account","personalAccessToken":"token"}`
	flexmailTestAuthorization = "Basic YWNjb3VudDp0b2tlbg=="
	flexmailTestInterestID    = "550e8400-e29b-41d4-a716-446655440000"
)

type flexmailTestCapture struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

func newFlexmailTestExecutor(t *testing.T, status int, response string, header http.Header, capture *flexmailTestCapture) *flexmailExecutor {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.method = r.Method
		capture.path = r.URL.Path
		capture.query = r.URL.Query()
		capture.header = r.Header.Clone()
		capture.body, _ = io.ReadAll(r.Body)
		for name, values := range header {
			w.Header()[name] = values
		}
		w.WriteHeader(status)
		if status != http.StatusNoContent {
			_, _ = io.WriteString(w, response)
		}
	}))
	t.Cleanup(server.Close)

	return &flexmailExecutor{client: server.Client(), baseURL: server.URL}
}

func flexmailCollectionWant() map[string]any {
	items := []any{map[string]any{"id": float64(1)}, map[string]any{"id": float64(2)}}
	payload := map[string]any{
		"_embedded": map[string]any{"item": items},
		"total":     float64(2),
		"limit":     float64(10),
		"offset":    float64(0),
	}

	return map[string]any{
		"items":   items,
		"total":   float64(2),
		"limit":   float64(10),
		"offset":  float64(0),
		"payload": payload,
	}
}

func flexmailResourceWant() map[string]any {
	return map[string]any{"resource": map[string]any{"id": float64(7), "name": "interest"}}
}

func TestFlexmailActions(t *testing.T) {
	const collection = `{"_embedded":{"item":[{"id":1},{"id":2}]},"total":2,"limit":10,"offset":0}`
	const resource = `{"id":7,"name":"interest"}`
	created := func(location string) http.Header {
		return http.Header{"Location": {location}}
	}
	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		path     string
		query    url.Values
		body     string
		status   int
		response string
		header   http.Header
		want     any
	}{
		{
			name: "list_contacts", action: "flexmail.list_contacts",
			input:  map[string]any{"email": "a@b.co", "limit": float64(5), "offset": float64(10)},
			method: http.MethodGet, path: "/contacts", query: url.Values{"email": {"a@b.co"}, "limit": {"5"}, "offset": {"10"}},
			response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "create_contact", action: "flexmail.create_contact",
			input: map[string]any{
				"email": "a@b.co", "source": float64(3), "first_name": " Ann ", "name": " Lee ",
				"language": "en", "custom_fields": map[string]any{"company": "Acme"},
			},
			method: http.MethodPost, path: "/contacts",
			body:   `{"email":"a@b.co","source":3,"first_name":"Ann","name":"Lee","language":"en","custom_fields":{"company":"Acme"}}`,
			status: http.StatusCreated, header: created("/contacts/42"),
			want: map[string]any{"id": int64(42), "location": "/contacts/42"},
		},
		{
			name: "get_contact", action: "flexmail.get_contact", input: map[string]any{"id": float64(42)},
			method: http.MethodGet, path: "/contacts/42", response: resource, want: flexmailResourceWant(),
		},
		{
			name: "update_contact", action: "flexmail.update_contact",
			input:  map[string]any{"id": float64(42), "first_name": " Ann ", "language": "fr", "custom_fields": map[string]any{"k": "v"}},
			method: http.MethodPatch, path: "/contacts/42",
			body:     `{"first_name":"Ann","language":"fr","custom_fields":{"k":"v"}}`,
			response: resource, want: flexmailResourceWant(),
		},
		{
			name: "unsubscribe_contact", action: "flexmail.unsubscribe_contact", input: map[string]any{"id": float64(42)},
			method: http.MethodPost, path: "/contacts/42/unsubscribe", status: http.StatusNoContent,
			want: map[string]any{"ok": true},
		},
		{
			name: "list_custom_fields", action: "flexmail.list_custom_fields",
			input:  map[string]any{"type": "free_text", "language": " en "},
			method: http.MethodGet, path: "/custom-fields", query: url.Values{"type": {"free_text"}, "language": {"en"}},
			response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "list_interests", action: "flexmail.list_interests",
			input: map[string]any{
				"name": " Gold ", "visibility": "public", "order_by": "name", "order_direction": "desc",
				"limit": float64(2), "offset": float64(1),
			},
			method: http.MethodGet, path: "/interests",
			query:    url.Values{"name": {"Gold"}, "visibility": {"public"}, "order_by": {"name"}, "order_direction": {"desc"}, "limit": {"2"}, "offset": {"1"}},
			response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "create_interest", action: "flexmail.create_interest",
			input:  map[string]any{"name": " My Interest ", "visibility": "public", "label": " L ", "description": " D "},
			method: http.MethodPost, path: "/interests",
			body:   `{"name":"My Interest","visibility":"public","label":"L","description":"D"}`,
			status: http.StatusCreated, header: created("/interests/" + flexmailTestInterestID),
			want: map[string]any{"id": flexmailTestInterestID, "location": "/interests/" + flexmailTestInterestID},
		},
		{
			name: "get_interest", action: "flexmail.get_interest", input: map[string]any{"id": flexmailTestInterestID},
			method: http.MethodGet, path: "/interests/" + flexmailTestInterestID, response: resource, want: flexmailResourceWant(),
		},
		{
			name: "update_interest", action: "flexmail.update_interest",
			input:  map[string]any{"id": flexmailTestInterestID, "name": " New ", "visibility": "private"},
			method: http.MethodPatch, path: "/interests/" + flexmailTestInterestID,
			body:     `{"name":"New","visibility":"private"}`,
			response: resource, want: flexmailResourceWant(),
		},
		{
			name: "delete_interest", action: "flexmail.delete_interest", input: map[string]any{"id": flexmailTestInterestID},
			method: http.MethodDelete, path: "/interests/" + flexmailTestInterestID, status: http.StatusNoContent,
			want: map[string]any{"ok": true},
		},
		{
			name: "list_contact_interest_subscriptions", action: "flexmail.list_contact_interest_subscriptions", input: map[string]any{"id": float64(42)},
			method: http.MethodGet, path: "/contacts/42/interest-subscriptions", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "add_contact_interest_subscription", action: "flexmail.add_contact_interest_subscription",
			input:  map[string]any{"contactId": float64(42), "interestId": flexmailTestInterestID},
			method: http.MethodPost, path: "/contacts/42/interest-subscriptions",
			body:   `{"interest_id":"` + flexmailTestInterestID + `"}`,
			status: http.StatusCreated, header: created("/contacts/42/interest-subscriptions/9"),
			want: map[string]any{"id": int64(9), "location": "/contacts/42/interest-subscriptions/9"},
		},
		{
			name: "remove_contact_interest_subscription", action: "flexmail.remove_contact_interest_subscription",
			input:  map[string]any{"contactId": float64(42), "interestId": flexmailTestInterestID},
			method: http.MethodDelete, path: "/contacts/42/interest-subscriptions/" + flexmailTestInterestID,
			status: http.StatusNoContent, want: map[string]any{"ok": true},
		},
		{
			name: "list_contact_preferences", action: "flexmail.list_contact_preferences", input: map[string]any{"id": float64(42)},
			method: http.MethodGet, path: "/contacts/42/preferences", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "add_contact_preference_subscription", action: "flexmail.add_contact_preference_subscription",
			input:  map[string]any{"contactId": float64(42), "preferenceId": float64(7)},
			method: http.MethodPost, path: "/contact-preference-subscriptions",
			body:   `{"contact_id":42,"preference_id":7}`,
			status: http.StatusCreated, header: created("/contact-preference-subscriptions/5-7"),
			want: map[string]any{"id": "5-7", "location": "/contact-preference-subscriptions/5-7"},
		},
		{
			name: "remove_contact_preference_subscription", action: "flexmail.remove_contact_preference_subscription",
			input:  map[string]any{"id": " 5-7 "},
			method: http.MethodDelete, path: "/contact-preference-subscriptions/5-7",
			status: http.StatusNoContent, want: map[string]any{"ok": true},
		},
		{
			name: "list_contact_sources", action: "flexmail.list_contact_sources", input: map[string]any{"id": float64(42)},
			method: http.MethodGet, path: "/contacts/42/sources", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "list_account_contact_languages", action: "flexmail.list_account_contact_languages",
			method: http.MethodGet, path: "/account-contact-languages", response: resource, want: flexmailResourceWant(),
		},
		{
			name: "list_interest_labels", action: "flexmail.list_interest_labels",
			method: http.MethodGet, path: "/interest-labels", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "list_preferences", action: "flexmail.list_preferences",
			method: http.MethodGet, path: "/preferences", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "list_segments", action: "flexmail.list_segments",
			method: http.MethodGet, path: "/segments", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "list_sources", action: "flexmail.list_sources",
			method: http.MethodGet, path: "/sources", response: collection, want: flexmailCollectionWant(),
		},
		{
			name: "get_source", action: "flexmail.get_source", input: map[string]any{"id": float64(7)},
			method: http.MethodGet, path: "/sources/7", response: resource, want: flexmailResourceWant(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture := &flexmailTestCapture{}
			status := tc.status
			if status == 0 {
				status = http.StatusOK
			}
			executor := newFlexmailTestExecutor(t, status, tc.response, tc.header, capture)
			input := tc.input
			if input == nil {
				input = map[string]any{}
			}
			got, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: input, Credentials: flexmailTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute(%s) = %v", tc.action, err)
			}
			if capture.method != tc.method || capture.path != tc.path {
				t.Fatalf("request = %s %s, want %s %s", capture.method, capture.path, tc.method, tc.path)
			}
			if len(tc.query) == 0 {
				if len(capture.query) != 0 {
					t.Fatalf("query = %v, want none", capture.query)
				}
			} else if !reflect.DeepEqual(capture.query, tc.query) {
				t.Fatalf("query = %v, want %v", capture.query, tc.query)
			}
			if header := capture.header.Get("authorization"); header != flexmailTestAuthorization {
				t.Fatalf("authorization = %q", header)
			}
			if header := capture.header.Get("accept"); header != "application/hal+json, application/json" {
				t.Fatalf("accept = %q", header)
			}
			if tc.body == "" {
				if len(capture.body) != 0 {
					t.Fatalf("body = %s, want none", capture.body)
				}
			} else {
				if header := capture.header.Get("content-type"); header != "application/json" {
					t.Fatalf("content-type = %q", header)
				}
				var want, sent any
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Fatalf("want body: %v", err)
				}
				if err := json.Unmarshal(capture.body, &sent); err != nil {
					t.Fatalf("sent body %s: %v", capture.body, err)
				}
				if !reflect.DeepEqual(sent, want) {
					t.Fatalf("body = %s, want %s", capture.body, tc.body)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("output = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestFlexmailInputValidation(t *testing.T) {
	executor := &flexmailExecutor{client: http.DefaultClient, baseURL: flexmailBaseURL}
	cases := []struct {
		name        string
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{name: "missing credential", action: "flexmail.list_contacts", code: "connection_credential_invalid"},
		{name: "invalid credential JSON", action: "flexmail.list_contacts", credentials: "nope", code: "connection_credential_invalid"},
		{name: "missing account id", action: "flexmail.list_contacts", credentials: `{"personalAccessToken":"token"}`, code: "connection_credential_invalid"},
		{name: "missing token", action: "flexmail.list_contacts", credentials: `{"accountId":"account"}`, code: "connection_credential_invalid"},
		{name: "unsupported action", action: "flexmail.nope", code: "action_not_found"},
		{name: "missing contact id", action: "flexmail.get_contact", code: "invalid_input"},
		{name: "invalid first name", action: "flexmail.create_contact", input: map[string]any{"first_name": float64(1)}, code: "invalid_input"},
		{name: "unsupported language", action: "flexmail.create_contact", input: map[string]any{"language": "xx"}, code: "invalid_input"},
		{name: "blank interest name", action: "flexmail.create_interest", input: map[string]any{"name": "  "}, code: "invalid_input"},
		{name: "blank updated interest name", action: "flexmail.update_interest", input: map[string]any{"id": flexmailTestInterestID, "name": "  "}, code: "invalid_input"},
		{name: "blank compound id", action: "flexmail.remove_contact_preference_subscription", input: map[string]any{"id": "  "}, code: "invalid_input"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			credentials := tc.credentials
			if credentials == "" && tc.name != "missing credential" {
				credentials = flexmailTestCredentials
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, tc.code)
		})
	}
}

func TestFlexmailErrorMapping(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		code    string
		httpErr int
		message string
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"title":"nope"}`, code: "provider_error", httpErr: http.StatusBadGateway},
		{name: "forbidden", status: http.StatusForbidden, body: `{"title":"nope"}`, code: "provider_error", httpErr: http.StatusBadGateway},
		{name: "rate limited", status: http.StatusTooManyRequests, body: `{"detail":"slow down"}`, code: "rate_limited", httpErr: http.StatusTooManyRequests},
		{name: "bad request", status: http.StatusBadRequest, body: `{"detail":"bad email"}`, code: "provider_error", httpErr: http.StatusBadRequest, message: "bad email"},
		{name: "server error", status: http.StatusInternalServerError, body: "boom", code: "provider_error", httpErr: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture := &flexmailTestCapture{}
			executor := newFlexmailTestExecutor(t, tc.status, tc.body, nil, capture)
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "flexmail.list_contacts", Input: map[string]any{}, Credentials: flexmailTestCredentials,
			})
			runtimeError := requireRuntimeError(t, err, tc.code)
			if runtimeError.Status != tc.httpErr {
				t.Fatalf("status = %d, want %d", runtimeError.Status, tc.httpErr)
			}
			if tc.message != "" && runtimeError.Message != tc.message {
				t.Fatalf("message = %q, want %q", runtimeError.Message, tc.message)
			}
		})
	}
}

func TestFlexmailInvalidResponses(t *testing.T) {
	cases := []struct {
		name     string
		action   string
		response string
	}{
		{name: "invalid JSON", action: "flexmail.list_contacts", response: "not json"},
		{name: "collection is not an object", action: "flexmail.list_contacts", response: `[]`},
		{name: "resource is not an object", action: "flexmail.get_contact", response: `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture := &flexmailTestCapture{}
			executor := newFlexmailTestExecutor(t, http.StatusOK, tc.response, nil, capture)
			input := map[string]any{}
			if tc.action == "flexmail.get_contact" {
				input["id"] = float64(1)
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: input, Credentials: flexmailTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestFlexmailIdentity(t *testing.T) {
	response := `{"user":{"first_name":"Ada","name":"Lovelace","email":"ada@example.com"}}`
	capture := &flexmailTestCapture{}
	executor := newFlexmailTestExecutor(t, http.StatusOK, response, nil, capture)
	identity, err := executor.QueryIdentity(context.Background(), flexmailTestCredentials)
	if err != nil {
		t.Fatalf("QueryIdentity() = %v", err)
	}
	if identity != "account" {
		t.Fatalf("identity = %q, want account", identity)
	}
	if capture.method != http.MethodGet || capture.path != "/" {
		t.Fatalf("request = %s %s, want GET /", capture.method, capture.path)
	}
	if header := capture.header.Get("authorization"); header != flexmailTestAuthorization {
		t.Fatalf("authorization = %q", header)
	}

	rejected := newFlexmailTestExecutor(t, http.StatusUnauthorized, `{"title":"bad token"}`, nil, &flexmailTestCapture{})
	_, err = rejected.QueryIdentity(context.Background(), flexmailTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	failed := newFlexmailTestExecutor(t, http.StatusInternalServerError, "", nil, &flexmailTestCapture{})
	_, err = failed.QueryIdentity(context.Background(), flexmailTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFlexmailProxy(t *testing.T) {
	capture := &flexmailTestCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.method = r.Method
		capture.path = r.URL.Path
		capture.query = r.URL.Query()
		capture.header = r.Header.Clone()
		capture.body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(server.Close)

	proxy := NewFlexmailProxy()
	proxy.executor.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	response, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Service:     "flexmail",
		Method:      http.MethodPost,
		Path:        "/contacts",
		Query:       url.Values{"limit": {"1"}},
		Headers:     map[string][]string{"authorization": {"Bearer caller"}, "x-extra": {"kept"}},
		Body:        []byte(`{"email":"a@b.co"}`),
		ContentType: "application/json",
		Credentials: flexmailTestCredentials,
	})
	if err != nil {
		t.Fatalf("Proxy() = %v", err)
	}
	if response.Status != http.StatusOK || string(response.Body) != `{"ok":true}` {
		t.Fatalf("response = %d %s", response.Status, response.Body)
	}
	if capture.method != http.MethodPost || capture.path != "/contacts" || capture.query.Get("limit") != "1" {
		t.Fatalf("request = %s %s?%s", capture.method, capture.path, capture.query.Encode())
	}
	if header := capture.header.Get("authorization"); header != flexmailTestAuthorization {
		t.Fatalf("authorization = %q", header)
	}
	if header := capture.header.Get("accept"); header != "application/hal+json, application/json" {
		t.Fatalf("accept = %q", header)
	}
	if header := capture.header.Get("x-extra"); header != "kept" {
		t.Fatalf("x-extra = %q", header)
	}
	if string(capture.body) != `{"email":"a@b.co"}` {
		t.Fatalf("body = %s", capture.body)
	}

	_, err = proxy.Proxy(ctx, contract.ProxyRequest{Method: http.MethodGet, Path: "/", Credentials: "nope"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func requireRuntimeError(t *testing.T, err error, code string) *contract.RuntimeError {
	t.Helper()
	runtimeError, ok := err.(*contract.RuntimeError)
	if !ok || runtimeError.Code != code {
		t.Fatalf("error = %v, want runtime code %q", err, code)
	}

	return runtimeError
}
