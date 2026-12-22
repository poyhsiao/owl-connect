package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func TestAvochatoActions(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	var lastMethod, lastPath, lastEscapedPath, lastQuery, lastBody, lastAccept, lastUserAgent, lastContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastEscapedPath, lastQuery = r.Method, r.URL.Path, r.URL.EscapedPath(), r.URL.RawQuery
		lastAccept, lastUserAgent, lastContentType = r.Header.Get("accept"), r.Header.Get("user-agent"), r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		switch {
		case r.URL.Path == "/v1/whoami":
			_, _ = io.WriteString(w, `{"data":{"account":{"id":"A1","name":"Acme"},"user":{"id":"U1","name":"Kim"},"origin":"api","created_at":"2024-01-02"}}`)
		case r.URL.Path == "/v1/contacts" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"contacts":[{"id":"c1","phone":"+1"}],"next_page":"next","size":1}}`)
		case r.URL.Path == "/v1/contacts" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"contact":{"id":"c9","phone":"+1555"}}}`)
		case r.URL.Path == "/v1/contacts/a b,c,d":
			_, _ = io.WriteString(w, `{"data":{"contacts":[{"id":"a b"}],"page":3}}`)
		case r.URL.Path == "/v1/messages" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"messages":[{"uuid":"m1"}]},"page":4}`)
		case r.URL.Path == "/v1/messages" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"message":{"uuid":"m2"}}}`)
		case r.URL.Path == "/v1/messages/ev/1":
			_, _ = io.WriteString(w, `{"data":{"message":{"uuid":"m1","event_id":"ev/1"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &avochatoExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"authId":"id","authSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "avochato.get_current_identity", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get current identity: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v1/whoami" || lastQuery != "auth_id=id&auth_secret=secret" {
		t.Fatalf("identity request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if lastAccept != "application/json" || lastUserAgent != providers.ProviderUserAgent {
		t.Fatalf("identity headers = %q %q", lastAccept, lastUserAgent)
	}
	identity := out.(map[string]any)
	if identity["account"].(map[string]any)["id"] != "A1" || identity["user"].(map[string]any)["id"] != "U1" ||
		identity["origin"] != "api" || identity["createdAt"] != "2024-01-02" {
		t.Fatalf("identity = %#v", identity)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "avochato.list_contacts",
		Input:       map[string]any{"afterPage": "cursor 1", "limit": float64(25)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list contacts: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v1/contacts" || lastQuery != "after_page=cursor+1&auth_id=id&auth_secret=secret&limit=25" {
		t.Fatalf("list contacts request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	contacts := out.(map[string]any)
	if len(contacts["contacts"].([]any)) != 1 || contacts["nextPage"] != "next" || contacts["size"] != int64(1) {
		t.Fatalf("list contacts = %#v", contacts)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "avochato.get_contacts",
		Input:       map[string]any{"ids": []any{"a b", "c,d"}, "page": float64(2)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get contacts: %v", err)
	}
	if lastPath != "/v1/contacts/a b,c,d" || lastEscapedPath != "/v1/contacts/a%20b%2Cc%2Cd" {
		t.Fatalf("get contacts path = %q (%q)", lastPath, lastEscapedPath)
	}
	if lastQuery != "auth_id=id&auth_secret=secret&page=2" {
		t.Fatalf("get contacts query = %q", lastQuery)
	}
	if out.(map[string]any)["page"] != int64(3) {
		t.Fatalf("get contacts = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "avochato.upsert_contact",
		Input: map[string]any{
			"phone": "+1555", "name": "Kim", "optedOut": true, "priority": float64(2), "allowEmptyFields": false,
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("upsert contact: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/v1/contacts" || lastContentType != "application/json" {
		t.Fatalf("upsert request = %s %s %q", lastMethod, lastPath, lastContentType)
	}
	var upsertBody map[string]any
	if err := json.Unmarshal([]byte(lastBody), &upsertBody); err != nil {
		t.Fatalf("upsert body: %v", err)
	}
	upserted := upsertBody["contacts"].([]any)[0].(map[string]any)
	if upsertBody["auth_id"] != "id" || upsertBody["auth_secret"] != "secret" || upsertBody["allow_empty_fields"] != false {
		t.Fatalf("upsert body = %#v", upsertBody)
	}
	if upserted["phone"] != "+1555" || upserted["name"] != "Kim" || upserted["opted_out"] != true || upserted["priority"] != float64(2) {
		t.Fatalf("upsert contact = %#v", upserted)
	}
	if out.(map[string]any)["contact"].(map[string]any)["id"] != "c9" {
		t.Fatalf("upsert output = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "avochato.list_messages",
		Input: map[string]any{
			"query": "hello", "page": float64(2), "direction": "in", "status": "delivered",
			"from": "+1", "to": "+2", "createdFrom": float64(1000), "createdTo": float64(2000),
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	wantQuery := url.Values{
		"auth_id":          {"id"},
		"auth_secret":      {"secret"},
		"created_at[from]": {"1000"},
		"created_at[to]":   {"2000"},
		"direction":        {"in"},
		"from":             {"+1"},
		"page":             {"2"},
		"query":            {"hello"},
		"status":           {"delivered"},
		"to":               {"+2"},
	}.Encode()
	if lastPath != "/v1/messages" || lastQuery != wantQuery {
		t.Fatalf("list messages request = %s?%s, want %s", lastPath, lastQuery, wantQuery)
	}
	if out.(map[string]any)["page"] != int64(4) {
		t.Fatalf("list messages = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "avochato.get_message",
		Input:       map[string]any{"eventId": "ev/1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get message: %v", err)
	}
	if lastEscapedPath != "/v1/messages/ev%2F1" || lastQuery != "auth_id=id&auth_secret=secret" {
		t.Fatalf("get message request = %q?%s", lastEscapedPath, lastQuery)
	}
	if out.(map[string]any)["message"].(map[string]any)["uuid"] != "m1" {
		t.Fatalf("get message = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "avochato.send_message",
		Input: map[string]any{
			"phone": "+1", "message": "hi", "markAddressed": true,
			"statusCallback": "https://example.test/cb", "sendAsUserId": "u1",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("send message: %v", err)
	}
	var sendBody map[string]any
	if err := json.Unmarshal([]byte(lastBody), &sendBody); err != nil {
		t.Fatalf("send body: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/v1/messages" || sendBody["auth_id"] != "id" ||
		sendBody["mark_addressed"] != true || sendBody["status_callback"] != "https://example.test/cb" || sendBody["send_as_user_id"] != "u1" {
		t.Fatalf("send request = %s %s %#v", lastMethod, lastPath, sendBody)
	}
	if out.(map[string]any)["message"].(map[string]any)["uuid"] != "m2" {
		t.Fatalf("send message = %#v", out)
	}

	for _, test := range []struct {
		name string
		req  contract.ExecuteRequest
	}{
		{"get contacts without ids", contract.ExecuteRequest{ActionID: "avochato.get_contacts", Input: map[string]any{}}},
		{"get contacts empty ids", contract.ExecuteRequest{ActionID: "avochato.get_contacts", Input: map[string]any{"ids": []any{}}}},
		{"get contacts non-string id", contract.ExecuteRequest{ActionID: "avochato.get_contacts", Input: map[string]any{"ids": []any{float64(1)}}}},
		{"get message without event id", contract.ExecuteRequest{ActionID: "avochato.get_message", Input: map[string]any{}}},
		{"upsert without phone", contract.ExecuteRequest{ActionID: "avochato.upsert_contact", Input: map[string]any{"name": "Kim"}}},
		{"send without message", contract.ExecuteRequest{ActionID: "avochato.send_message", Input: map[string]any{"phone": "+1"}}},
	} {
		test.req.Credentials = credentials
		_, err := executor.Execute(ctx, test.req)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, credential := range []string{"", "not-json", `{"authId":"id"}`, `{"authSecret":"secret"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "avochato.list_contacts", Input: map[string]any{}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "avochato.unknown", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		apiStatus = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "avochato.list_contacts", Input: map[string]any{}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAvochatoEncodeComponent(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		value string
		want  string
	}{
		{value: "contact id", want: "contact%20id"},
		{value: "é", want: "%C3%A9"},
		{value: "a-b_c.d!e~f*g'h(i)j", want: "a-b_c.d!e~f*g'h(i)j"},
	} {
		if got := avochatoEncodeComponent(test.value); got != test.want {
			t.Fatalf("avochatoEncodeComponent(%q) = %q, want %q", test.value, got, test.want)
		}
	}
}

func TestAvochatoIdentityAndProxy(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	var lastMethod, lastPath, lastQuery, lastBody, lastContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		lastContentType = r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/whoami":
			_, _ = io.WriteString(w, `{"data":{"account":{"id":"A1","name":"Acme"},"user":{"id":"U1"}}}`)
		case "/v1/contacts":
			_, _ = io.WriteString(w, `{"echo":"secret"}`)
		case "/v1/messages":
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &avochatoExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"authId":"id","authSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "avochato:A1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if lastPath != "/v1/whoami" || lastQuery != "auth_id=id&auth_secret=secret" {
		t.Fatalf("identity request = %s?%s", lastPath, lastQuery)
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "connection_credential_invalid"},
		{http.StatusForbidden, "connection_credential_invalid"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		apiStatus = test.status
		_, err := executor.QueryIdentity(context.Background(), credentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
	apiStatus = http.StatusOK

	proxy := &avochatoProxy{executor: executor}
	response, err := proxy.Proxy(context.Background(), contract.ProxyRequest{
		Service:     "avochato",
		Method:      http.MethodGet,
		Path:        "/v1/contacts",
		Query:       map[string][]string{"limit": {"5"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("proxy get: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v1/contacts" || lastQuery != "auth_id=id&auth_secret=secret&limit=5" {
		t.Fatalf("proxy get request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if response.Status != http.StatusOK || string(response.Body) != `{"echo":"[redacted]"}` {
		t.Fatalf("proxy get response = %d %s", response.Status, response.Body)
	}

	response, err = proxy.Proxy(context.Background(), contract.ProxyRequest{
		Service:     "avochato",
		Method:      http.MethodPost,
		Path:        "/v1/messages",
		Body:        []byte(`{"phone":"+1"}`),
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("proxy post: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("proxy body: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/v1/messages" || lastContentType != "application/json" ||
		body["phone"] != "+1" || body["auth_id"] != "id" || body["auth_secret"] != "secret" {
		t.Fatalf("proxy post request = %s %s %q %#v", lastMethod, lastPath, lastContentType, body)
	}
	if response.Status != http.StatusOK {
		t.Fatalf("proxy post response = %d", response.Status)
	}

	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "avochato", Method: http.MethodPost, Path: "/v1/messages", Body: []byte(`[1]`), Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "avochato", Method: http.MethodGet, Path: "v1/contacts", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "avochato", Method: http.MethodGet, Path: "/v1/contacts", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
