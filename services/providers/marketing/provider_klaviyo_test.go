package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKlaviyoExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "klaviyo-secret-123"
	var requests []string
	status := http.StatusOK
	body := `{"data":{"id":"acct-1","type":"accounts"}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization")+" "+r.Header.Get("revision")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKlaviyoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klaviyo.validate_account", Credentials: credentials})
	if err != nil {
		t.Fatalf("validate_account: %v", err)
	}
	if record := out.(map[string]any); record["account"].(map[string]any)["id"] != "acct-1" {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /api/accounts/ Klaviyo-API-Key "+key+" 2026-04-15 " {
		t.Fatalf("account request = %q", requests[0])
	}

	body = `{"data":[{"id":"p1","type":"profiles"}],"links":{"next":"x"},"meta":{"count":1}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.list_profiles",
		Credentials: credentials,
		Input:       map[string]any{"pageSize": float64(5), "filter": "equals(email,'a@b.c')"},
	})
	if err != nil {
		t.Fatalf("list_profiles: %v", err)
	}
	if record := out.(map[string]any); len(record["data"].([]any)) != 1 || record["links"].(map[string]any)["next"] != "x" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[1], "page%5Bsize%5D=5") || !strings.Contains(requests[1], "filter=") {
		t.Fatalf("list_profiles request = %q", requests[1])
	}

	body = `{"data":{"id":"p1","type":"profiles"}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.get_profile",
		Credentials: credentials,
		Input:       map[string]any{"profileId": "p1"},
	}); err != nil {
		t.Fatalf("get_profile: %v", err)
	}
	if !strings.Contains(requests[2], "/api/profiles/p1/") {
		t.Fatalf("get_profile request = %q", requests[2])
	}

	body = `{"data":[{"id":"c1","type":"campaigns"}]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.list_campaigns",
		Credentials: credentials,
		Input:       map[string]any{"channel": "email"},
	}); err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	parts := strings.Fields(requests[3])
	query, err := url.ParseQuery(strings.Split(parts[1], "?")[1])
	if err != nil || query.Get("filter") != "equals(messages.channel,'email')" {
		t.Fatalf("list_campaigns request = %q (err %v)", requests[3], err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.get_campaign",
		Credentials: credentials,
		Input:       map[string]any{"campaignId": "c1"},
	}); err != nil {
		t.Fatalf("get_campaign: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.list_events",
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list_events: %v", err)
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.create_event",
		Credentials: credentials,
		Input: map[string]any{
			"metricName": "Ordered",
			"profile":    map[string]any{"email": "a@b.c"},
			"value":      float64(10),
		},
	})
	if err != nil {
		t.Fatalf("create_event: %v", err)
	}
	if record := out.(map[string]any); record["accepted"] != true {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[6], "POST /api/events/") || !strings.Contains(requests[6], `"name":"Ordered"`) ||
		!strings.Contains(requests[6], `"email":"a@b.c"`) {
		t.Fatalf("create_event request = %q", requests[6])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.create_event",
		Credentials: credentials,
		Input:       map[string]any{"metricName": "Ordered", "profile": map[string]any{}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.list_campaigns",
		Credentials: credentials,
		Input:       map[string]any{"channel": "fax"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klaviyo.list_profiles",
		Credentials: credentials,
		Input:       map[string]any{"pageSize": float64(500)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klaviyo.list_profiles", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klaviyo.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"errors":[{"detail":"slow down"}]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klaviyo.list_profiles", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"errors":[{"detail":"bad `+key+`"}]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klaviyo.list_profiles", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
