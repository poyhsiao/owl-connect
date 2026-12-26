package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clickSendTestCredentials = `{"apiKey":"key","username":"user"}`

func newClickSendTestExecutor(t *testing.T, handler http.HandlerFunc) *clickSendExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClickSendExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestClickSendActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var listQuery url.Values
	bodies := map[string]map[string]any{}
	executor := newClickSendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if r.URL.Path == "/lists" && r.Method == http.MethodGet {
			listQuery = r.URL.Query()
		}
		if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		switch r.URL.Path {
		case "/account", "/lists", "/lists/3", "/lists/3/contacts", "/lists/3/contacts/4", "/sms/send", "/sms/price":
			_, _ = io.WriteString(w, `{"response_code":"200","response_msg":"SUCCESS","data":{"id":1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"response_msg":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"clicksend.get_account", nil},
		{"clicksend.send_sms", map[string]any{"messages": []any{map[string]any{"body": "hi", "to": "+1555"}}, "shorten_urls": true}},
		{"clicksend.calculate_sms_price", map[string]any{"messages": []any{map[string]any{"body": "hi"}}}},
		{"clicksend.list_contact_lists", map[string]any{"page": 2, "limit": 50}},
		{"clicksend.create_contact_list", map[string]any{"list_name": "Leads"}},
		{"clicksend.get_contact_list", map[string]any{"list_id": 3}},
		{"clicksend.update_contact_list", map[string]any{"list_id": 3, "list_name": "Renamed"}},
		{"clicksend.delete_contact_list", map[string]any{"list_id": 3}},
		{"clicksend.list_contacts", map[string]any{"list_id": 3, "page": 1, "limit": 10}},
		{"clicksend.create_contact", map[string]any{"list_id": 3, "contact": map[string]any{"phone_number": "+1555", "first_name": "Ada"}}},
		{"clicksend.get_contact", map[string]any{"list_id": 3, "contact_id": 4}},
		{"clicksend.update_contact", map[string]any{"list_id": 3, "contact_id": 4, "contact": map[string]any{"first_name": "Grace"}}},
		{"clicksend.delete_contact", map[string]any{"list_id": 3, "contact_id": 4}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: clickSendTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		envelope := out.(map[string]any)
		if envelope["responseCode"] != "200" || envelope["responseMessage"] != "SUCCESS" {
			t.Fatalf("%s envelope = %#v", tc.action, envelope)
		}
	}
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:key"))
	if authorization != wantAuthorization {
		t.Fatalf("authorization = %q", authorization)
	}
	if listQuery.Get("page") != "2" || listQuery.Get("limit") != "50" {
		t.Fatalf("list query = %#v", listQuery)
	}
	if bodies["POST /lists"]["list_name"] != "Leads" || bodies["PUT /lists/3"]["list_name"] != "Renamed" {
		t.Fatalf("list bodies = %#v", bodies)
	}
	if bodies["POST /sms/send"]["shorten_urls"] != true {
		t.Fatalf("sms body = %#v", bodies["POST /sms/send"])
	}
	if bodies["PUT /lists/3/contacts/4"]["first_name"] != "Grace" {
		t.Fatalf("contact body = %#v", bodies["PUT /lists/3/contacts/4"])
	}
}

func TestClickSendInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newClickSendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "clicksend.create_contact_list"},
		{ActionID: "clicksend.get_contact_list", Input: map[string]any{"list_id": 0}},
		{ActionID: "clicksend.list_contacts"},
		{ActionID: "clicksend.create_contact", Input: map[string]any{"list_id": 3}},
		{ActionID: "clicksend.get_contact", Input: map[string]any{"list_id": 3}},
		{ActionID: "clicksend.list_contact_lists", Input: map[string]any{"limit": 1.5}},
	} {
		request.Credentials = clickSendTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clicksend.unknown", Credentials: clickSendTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestClickSendUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"response_msg":"bad"}`, "provider_error", http.StatusBadRequest},
		{"rate limited", http.StatusTooManyRequests, `{"response_msg":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"response_msg":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newClickSendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "clicksend.get_account", Credentials: clickSendTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestClickSendCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newClickSendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"username":"user"}`, `{"apiKey":"key"}`, `{"apiKey":"key","username":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clicksend.get_account", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := NewClickSendProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/account", Credentials: `{"apiKey":"key"}`})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestClickSendRedactsCredentialVariants(t *testing.T) {
	t.Parallel()

	const credentials = `{"apiKey":"s3cr3t","username":"user"}`
	token := base64.StdEncoding.EncodeToString([]byte("user:s3cr3t"))
	authorization := "Basic " + token
	secrets := []string{authorization, token, "s3cr3t"}

	assertRedacted := func(t *testing.T, text string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Fatalf("credential %q leaked in %q", secret, text)
			}
		}
		if !strings.Contains(text, "[REDACTED]") {
			t.Fatalf("expected [REDACTED] in %q", text)
		}
	}

	t.Run("status error", func(t *testing.T) {
		t.Parallel()
		executor := newClickSendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"response_msg":"failed `+authorization+` `+token+` s3cr3t"}`)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clicksend.get_account", Credentials: credentials,
		})
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) {
			t.Fatalf("error = %v, want a contract.RuntimeError", err)
		}
		assertRedacted(t, runtimeError.Message)
	})

	t.Run("transport error", func(t *testing.T) {
		t.Parallel()
		executor := NewClickSendExecutor()
		executor.client = &http.Client{Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("dial failed: " + authorization + " " + token + " s3cr3t")
			},
		}}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clicksend.get_account", Credentials: credentials,
		})
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) {
			t.Fatalf("error = %v, want a contract.RuntimeError", err)
		}
		assertRedacted(t, runtimeError.Message)
	})

	t.Run("proxy response", func(t *testing.T) {
		t.Parallel()
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"authorization":"`+r.Header.Get("Authorization")+`","token":"`+token+`","apiKey":"s3cr3t"}`)
		})
		proxy := NewClickSendProxy()
		proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
		proxy.forward.Resolve = providertest.PublicResolve

		response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
			Method: http.MethodGet, Path: "/account", Credentials: credentials,
		})
		if err != nil {
			t.Fatalf("proxy: %v", err)
		}
		assertRedacted(t, string(response.Body))
	})
}
