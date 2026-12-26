package marketing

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

const bettercontactTestCredentials = `{"apiKey":"secret","accountEmail":"owner@example.com"}`

func newBettercontactTestExecutor(t *testing.T, handler http.HandlerFunc) *bettercontactExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBettercontactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBettercontactGetAccountBalance(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"success":true,"credits_left":"42","email":"owner@example.com"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bettercontact.get_account_balance", Credentials: bettercontactTestCredentials,
		Input: map[string]any{"email": "override@example.com"},
	})
	if err != nil {
		t.Fatalf("get_account_balance: %v", err)
	}
	if gotQuery.Get("email") != "override@example.com" || gotQuery.Get("api_key") != "secret" {
		t.Fatalf("query = %#v", gotQuery)
	}
	result := out.(map[string]any)
	if result["success"] != true || result["creditsLeft"] != 42 || result["email"] != "owner@example.com" {
		t.Fatalf("output = %#v", out)
	}
	if result["raw"].(map[string]any)["credits_left"] != "42" {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestBettercontactSubmitEnrichment(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/async" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("api_key") != "" {
			t.Errorf("api_key sent outside /account: %#v", r.URL.Query())
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"success":true,"id":"req-1","message":"accepted"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bettercontact.submit_enrichment", Credentials: bettercontactTestCredentials,
		Input: map[string]any{
			"leads": []any{
				map[string]any{"firstName": " Ada ", "lastName": "Lovelace", "companyDomain": "example.com", "customFields": map[string]any{"source": "crm"}},
				map[string]any{"lastName": "Hopper"},
			},
			"enrichEmailAddress": true,
			"enrichPhoneNumber":  false,
			"webhookUrl":         "https://example.com/hook",
			"processFlowId":      "flow-1",
		},
	})
	if err != nil {
		t.Fatalf("submit_enrichment: %v", err)
	}
	if gotBody["enrich_email_address"] != true || gotBody["enrich_phone_number"] != false ||
		gotBody["webhook"] != "https://example.com/hook" || gotBody["process_flow"] != "flow-1" {
		t.Fatalf("body = %#v", gotBody)
	}
	leads := gotBody["data"].([]any)
	if len(leads) != 2 {
		t.Fatalf("leads = %#v", leads)
	}
	first := leads[0].(map[string]any)
	if first["first_name"] != "Ada" || first["last_name"] != "Lovelace" || first["company_domain"] != "example.com" {
		t.Fatalf("first lead = %#v", first)
	}
	if _, ok := first["company"]; ok {
		t.Fatalf("unset company sent: %#v", first)
	}
	if out.(map[string]any)["requestId"] != "req-1" || out.(map[string]any)["message"] != "accepted" {
		t.Fatalf("output = %#v", out)
	}
}

func TestBettercontactInvalidWebhookURL(t *testing.T) {
	t.Parallel()

	for _, webhook := range []string{"http://example.com/hook", "https://127.0.0.1/hook", "https://10.0.0.1/hook"} {
		t.Run(webhook, func(t *testing.T) {
			t.Parallel()

			executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request %s", r.URL.Path)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bettercontact.submit_enrichment", Credentials: bettercontactTestCredentials,
				Input: map[string]any{
					"leads":              []any{map[string]any{"lastName": "Hopper"}},
					"enrichEmailAddress": true,
					"enrichPhoneNumber":  false,
					"webhookUrl":         webhook,
				},
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBettercontactGetEnrichmentResult(t *testing.T) {
	t.Parallel()

	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/async/req-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{
			"id":"req-1","status":"completed","credits_consumed":2,"credits_left":"10",
			"summary":{"total":2,"valid":"1","catch_all":0},
			"data":[
				{"enriched":true,"email_provider":"outlook","contact_first_name":"Ada","contact_email_address":"ada@example.com","contact_gender":null},
				"skip"
			]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bettercontact.get_enrichment_result", Credentials: bettercontactTestCredentials,
		Input: map[string]any{"requestId": "req-1"},
	})
	if err != nil {
		t.Fatalf("get_enrichment_result: %v", err)
	}
	result := out.(map[string]any)
	if result["requestId"] != "req-1" || result["status"] != "completed" || result["creditsConsumed"] != 2 || result["creditsLeft"] != 10 {
		t.Fatalf("output = %#v", out)
	}
	summary := result["summary"].(map[string]any)
	if summary["total"] != 2 || summary["valid"] != 1 || summary["catchAll"] != 0 || summary["notFound"] != nil {
		t.Fatalf("summary = %#v", summary)
	}
	results := result["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}
	entry := results[0].(map[string]any)
	if entry["emailProvider"] != "outlook" || entry["contactGender"] != nil || entry["enriched"] != true {
		t.Fatalf("entry = %#v", entry)
	}
}

func TestBettercontactInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	noEmail := `{"apiKey":"secret"}`
	for _, tc := range []struct {
		name        string
		action      string
		input       map[string]any
		credentials string
	}{
		{"balance without email", "bettercontact.get_account_balance", nil, noEmail},
		{"submit missing leads", "bettercontact.submit_enrichment", map[string]any{"enrichEmailAddress": true, "enrichPhoneNumber": false}, bettercontactTestCredentials},
		{"submit non-object lead", "bettercontact.submit_enrichment", map[string]any{"leads": []any{"x"}, "enrichEmailAddress": true, "enrichPhoneNumber": false}, bettercontactTestCredentials},
		{"submit missing flag", "bettercontact.submit_enrichment", map[string]any{"leads": []any{map[string]any{"firstName": "Ada"}}}, bettercontactTestCredentials},
		{"result missing request", "bettercontact.get_enrichment_result", nil, bettercontactTestCredentials},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: tc.credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBettercontactUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bettercontact.get_enrichment_result", Credentials: bettercontactTestCredentials,
				Input: map[string]any{"requestId": "req-1"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBettercontactInvalidPayload(t *testing.T) {
	t.Parallel()

	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[1,2]`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bettercontact.get_enrichment_result", Credentials: bettercontactTestCredentials,
		Input: map[string]any{"requestId": "req-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBettercontactCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBettercontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bettercontact.get_enrichment_result", Credentials: credentials,
			Input: map[string]any{"requestId": "req-1"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
