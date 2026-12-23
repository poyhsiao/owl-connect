package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const atlasSoTestCredentials = `{"apiKey":"secret"}`

func newAtlasSoTestExecutor(t *testing.T, handler http.HandlerFunc) *atlasSoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAtlasSoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAtlasSoReadActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var sessionsQuery url.Values
	executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/accounts":
			_, _ = io.WriteString(w, `{"data":[{"id":"a1","name":"Acme"}],"total":3,"cursor":0,"limit":20}`)
		case "/v1/accounts/a1":
			_, _ = io.WriteString(w, `{"id":"a1","name":"Acme"}`)
		case "/v1/customers":
			_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"total":1,"cursor":null,"limit":null}`)
		case "/v1/customers/c1":
			_, _ = io.WriteString(w, `{"id":"c1","firstName":"Ada"}`)
		case "/v1/sessions":
			sessionsQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"data":[],"total":0,"cursor":0,"limit":20}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	accounts, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "atlas_so.list_accounts",
		Input:       map[string]any{"cursor": 1, "limit": 5},
		Credentials: atlasSoTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_accounts: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	accountsPayload := accounts.(map[string]any)
	if accountsPayload["total"] != int64(3) || accountsPayload["cursor"] != int64(0) {
		t.Fatalf("accounts = %#v", accountsPayload)
	}
	if len(accountsPayload["accounts"].([]any)) != 1 || accountsPayload["raw"] == nil {
		t.Fatalf("accounts = %#v", accountsPayload)
	}

	account, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "atlas_so.get_account",
		Input:       map[string]any{"id": "a1"},
		Credentials: atlasSoTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if account.(map[string]any)["account"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("account = %#v", account)
	}

	customers, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "atlas_so.list_customers",
		Credentials: atlasSoTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if customers.(map[string]any)["cursor"] != nil {
		t.Fatalf("customers = %#v", customers)
	}

	customer, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "atlas_so.get_customer",
		Input:       map[string]any{"id": "c1"},
		Credentials: atlasSoTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if customer.(map[string]any)["customer"].(map[string]any)["firstName"] != "Ada" {
		t.Fatalf("customer = %#v", customer)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "atlas_so.list_sessions",
		Input: map[string]any{
			"externalId":    "e1",
			"email":         "a@example.com",
			"pageUrl":       "https://example.com",
			"startedBefore": "2026-01-01T00:00:00Z",
			"startedAfter":  "2025-01-01T00:00:00Z",
		},
		Credentials: atlasSoTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	if sessionsQuery.Get("externalId") != "e1" || sessionsQuery.Get("email") != "a@example.com" ||
		sessionsQuery.Get("pageUrl") != "https://example.com" || sessionsQuery.Get("startedBefore") == "" {
		t.Fatalf("sessions query = %#v", sessionsQuery)
	}
}

func TestAtlasSoWriteActions(t *testing.T) {
	t.Parallel()

	bodies := map[string]map[string]any{}
	executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		bodies[r.URL.Path] = body
		_, _ = io.WriteString(w, `{"id":"x1"}`)
	})

	cases := []struct {
		action string
		path   string
		input  map[string]any
	}{
		{"atlas_so.upsert_account", "/v1/accounts/upsert", map[string]any{"name": "Acme", "email": nil, "customFields": map[string]any{"tier": "gold"}}},
		{"atlas_so.create_customer", "/v1/customers", map[string]any{"firstName": "Ada", "defaultSenders": map[string]any{"sms": "+1", "email": nil}}},
		{"atlas_so.update_customer", "/v1/customers/c1", map[string]any{"id": "c1", "lastName": "Lovelace"}},
		{"atlas_so.upsert_customer", "/v1/customers/upsert", map[string]any{"id": nil, "userId": "u1", "alternateEmails": []any{"a@x", "b@x"}, "alternatePhoneNumbers": []any{1}}},
		{"atlas_so.lookup_customer", "/v1/customers/lookup", map[string]any{"email": "a@x"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Input:       tc.input,
			Credentials: atlasSoTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		body := bodies[tc.path]
		if body == nil {
			t.Fatalf("%s: no body recorded for %s", tc.action, tc.path)
		}
	}

	if value, ok := bodies["/v1/accounts/upsert"]["email"]; !ok || value != nil {
		t.Fatalf("account body = %#v", bodies["/v1/accounts/upsert"])
	}
	senders := bodies["/v1/customers"]["defaultSenders"].(map[string]any)
	if senders["sms"] != "+1" {
		t.Fatalf("senders = %#v", senders)
	}
	if _, ok := senders["email"]; !ok || senders["email"] != nil {
		t.Fatalf("senders = %#v", senders)
	}
	upsert := bodies["/v1/customers/upsert"]
	if value, ok := upsert["id"]; !ok || value != nil {
		t.Fatalf("upsert = %#v", upsert)
	}
	if _, ok := upsert["alternatePhoneNumbers"]; ok {
		t.Fatalf("upsert = %#v", upsert)
	}
	if len(upsert["alternateEmails"].([]any)) != 2 {
		t.Fatalf("upsert = %#v", upsert)
	}
	if _, ok := bodies["/v1/customers/c1"]["id"]; ok {
		t.Fatalf("update body = %#v", bodies["/v1/customers/c1"])
	}
}

func TestAtlasSoInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, request := range []contract.ExecuteRequest{
		{ActionID: "atlas_so.get_account", Input: map[string]any{}},
		{ActionID: "atlas_so.get_customer", Input: map[string]any{"id": " "}},
		{ActionID: "atlas_so.update_customer", Input: map[string]any{}},
		{ActionID: "atlas_so.list_accounts", Input: map[string]any{"cursor": 1.5}},
		{ActionID: "atlas_so.list_accounts", Input: map[string]any{"limit": "5"}},
	} {
		request.Credentials = atlasSoTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "atlas_so.unknown",
		Credentials: atlasSoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestAtlasSoUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"message":"bad id"}`, "provider_error", http.StatusBadRequest},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "atlas_so.list_accounts",
				Credentials: atlasSoTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"not object", `[]`},
		{"no data array", `{"data":{}}`},
		{"non-integer total", `{"data":[],"total":1.5}`},
		{"item not object", `{"data":[1]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "atlas_so.list_accounts",
				Credentials: atlasSoTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestAtlasSoCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAtlasSoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "atlas_so.list_accounts",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
