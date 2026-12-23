package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bigmailerTestCredentials = `{"apiKey":"test-key"}`

func newBigmailerTestExecutor(t *testing.T, handler http.HandlerFunc) *bigmailerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &bigmailerExecutor{client: server.Client(), baseURL: server.URL}
}

func TestBigmailerListBrands(t *testing.T) {
	t.Parallel()

	executor := newBigmailerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/brands" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q", got)
		}
		if r.URL.Query().Get("limit") != "10" || r.URL.Query().Get("cursor") != "next" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"has_more":true,"cursor":"c2","total":2,"data":[{"id":"b1","name":"Acme","contact_limit":100,"num_contacts":3}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bigmailer.list_brands",
		Credentials: bigmailerTestCredentials,
		Input:       map[string]any{"limit": 10, "cursor": "next"},
	})
	if err != nil {
		t.Fatalf("list_brands: %v", err)
	}
	payload := out.(map[string]any)
	page := payload["page"].(map[string]any)
	if page["hasMore"] != true || page["cursor"] != "c2" || page["total"] != float64(2) {
		t.Fatalf("page = %#v", page)
	}
	brands := payload["brands"].([]any)
	if len(brands) != 1 || brands[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("brands = %#v", brands)
	}
	if brands[0].(map[string]any)["contactLimit"] != float64(100) {
		t.Fatalf("brand = %#v", brands[0])
	}
}

func TestBigmailerCreateContact(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newBigmailerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/brands/b1/contacts" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("validate") != "true" {
			t.Errorf("validate = %q", r.URL.Query().Get("validate"))
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"id":"c1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bigmailer.create_contact",
		Credentials: bigmailerTestCredentials,
		Input: map[string]any{
			"brandId": "b1", "email": "a@example.com", "validate": true,
			"fieldValues": []any{map[string]any{"name": "first", "string": "Ada"}},
			"listIds":     []any{"l1"},
		},
	})
	if err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	if out.(map[string]any)["id"] != "c1" {
		t.Fatalf("out = %#v", out)
	}
	if body["email"] != "a@example.com" || len(body["field_values"].([]any)) != 1 || len(body["list_ids"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}
}

func TestBigmailerInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBigmailerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing brand", "bigmailer.get_brand", map[string]any{}},
		{"missing list", "bigmailer.get_list", map[string]any{"brandId": "b1"}},
		{"missing contact email", "bigmailer.create_contact", map[string]any{"brandId": "b1"}},
		{"ambiguous field value", "bigmailer.create_contact", map[string]any{
			"brandId": "b1", "email": "a@example.com",
			"fieldValues": []any{map[string]any{"name": "first", "string": "Ada", "integer": 1}},
		}},
		{"bad limit", "bigmailer.list_brands", map[string]any{"limit": "ten"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Credentials: bigmailerTestCredentials, Input: test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBigmailerUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad brand","code":"invalid"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newBigmailerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bigmailer.list_brands", Credentials: bigmailerTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBigmailerCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBigmailerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bigmailer.list_brands", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBigmailerUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBigmailerExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigmailer.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
