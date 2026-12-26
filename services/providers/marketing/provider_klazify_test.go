package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKlazifyExecutorLookups(t *testing.T) {
	t.Parallel()
	const key = "klazify-secret-456"
	var requests []string
	status := http.StatusOK
	body := `{"success":true,"domain":{"domain_url":"example.com","categories":[{"name":"Tech","confidence":0.9}],"social_media":{"facebook_url":"https://fb.me/x"}},"objects":{"company":{"name":"Example Inc","tech_stack":["Go"]}},"similar":["a.com"],"domain_registration_data":{"domain_expiration_date":"2027-01-01"},"api_usage":{"remaining_api_calls":90}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.Path+" "+r.Header.Get("authorization")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKlazifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klazify.categorize_url",
		Credentials: credentials,
		Input:       map[string]any{"url": "https://example.com"},
	})
	if err != nil {
		t.Fatalf("categorize_url: %v", err)
	}
	record := out.(map[string]any)
	if record["success"] != true || len(record["similarDomains"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "POST /categorize Bearer "+key+` {"refresh":null,"url":"https://example.com"}` &&
		!strings.Contains(requests[0], `"url":"https://example.com"`) {
		t.Fatalf("categorize request = %q", requests[0])
	}

	body = `{"success":true,"domain":{"domain_url":"example.com"}}`
	for _, action := range []string{
		"klazify.get_iab_categories", "klazify.get_company_data", "klazify.get_tech_stack",
		"klazify.get_domain_logo", "klazify.get_domain_expiration", "klazify.get_social_media_links",
		"klazify.get_similar_domains",
	} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    action,
			Credentials: credentials,
			Input:       map[string]any{"url": "https://example.com", "refresh": true},
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if len(requests) != 8 || requests[7] != `POST /similar_domain Bearer `+key+` {"refresh":true,"url":"https://example.com"}` {
		t.Fatalf("requests = %#v", requests)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klazify.categorize_url", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klazify.get_company_data", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klazify.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"rate limit exceeded"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klazify.categorize_url",
		Credentials: credentials,
		Input:       map[string]any{"url": "https://example.com"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klazify.categorize_url",
		Credentials: credentials,
		Input:       map[string]any{"url": "https://example.com"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
