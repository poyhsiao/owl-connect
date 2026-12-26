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

func TestKitExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "kit-secret-123"
	var requests []string
	status := http.StatusOK
	body := `{"user":{"id":1,"email":"owner@example.com"},"account":{"id":42,"name":"Shop","plan_type":"basic","primary_email_address":"owner@example.com","created_at":"2026-01-01","timezone":{"name":"UTC","friendly_name":"UTC","utc_offset":"+00:00"},"sending_addresses":[]}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("x-kit-api-key")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.get_current_account", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_current_account: %v", err)
	}
	if record := out.(map[string]any); record["account"].(map[string]any)["id"] != float64(42) {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /account "+key+" " {
		t.Fatalf("account request = %q", requests[0])
	}

	body = `{"subscribers":[{"id":1,"email_address":"a@b.c","state":"active","created_at":"2026-01-01","fields":{}}],"pagination":{"has_previous_page":false,"has_next_page":false,"start_cursor":"a","end_cursor":"b","per_page":10}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.list_subscribers",
		Credentials: credentials,
		Input:       map[string]any{"per_page": float64(10), "status": "active", "include": []any{"tags"}},
	})
	if err != nil {
		t.Fatalf("list_subscribers: %v", err)
	}
	if record := out.(map[string]any); len(record["subscribers"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[1], "per_page=10") || !strings.Contains(requests[1], "include=tags") {
		t.Fatalf("list_subscribers request = %q", requests[1])
	}

	body = `{"subscriber":{"id":2,"email_address":"new@b.c","state":"active","created_at":"2026-01-01","fields":{}}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.create_subscriber",
		Credentials: credentials,
		Input:       map[string]any{"email_address": "new@b.c", "first_name": "New"},
	}); err != nil {
		t.Fatalf("create_subscriber: %v", err)
	}
	if !strings.Contains(requests[2], `POST /subscribers `+key+` {"email_address":"new@b.c","first_name":"New"}`) {
		t.Fatalf("create_subscriber request = %q", requests[2])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.get_subscriber",
		Credentials: credentials,
		Input:       map[string]any{"id": float64(2)},
	}); err != nil {
		t.Fatalf("get_subscriber: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.update_subscriber",
		Credentials: credentials,
		Input:       map[string]any{"id": float64(2), "email_address": "new@b.c"},
	}); err != nil {
		t.Fatalf("update_subscriber: %v", err)
	}
	if requests[4] != `PUT /subscribers/2 `+key+` {"email_address":"new@b.c"}` {
		t.Fatalf("update_subscriber request = %q", requests[4])
	}

	body = `{"forms":[{"id":3,"name":"Form","created_at":"2026-01-01","type":"embed","embed_js":"x","embed_url":"y","archived":false,"uid":"u"}],"pagination":{}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.list_forms", Credentials: credentials}); err != nil {
		t.Fatalf("list_forms: %v", err)
	}
	body = `{"tags":[{"id":5,"name":"vip"}],"pagination":{}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.list_tags", Credentials: credentials}); err != nil {
		t.Fatalf("list_tags: %v", err)
	}
	body = `{"subscribers":[],"pagination":{}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.list_form_subscribers",
		Credentials: credentials,
		Input:       map[string]any{"form_id": float64(3)},
	}); err != nil {
		t.Fatalf("list_form_subscribers: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.list_tag_subscribers",
		Credentials: credentials,
		Input:       map[string]any{"tag_id": float64(5)},
	}); err != nil {
		t.Fatalf("list_tag_subscribers: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.create_subscriber",
		Credentials: credentials,
		Input:       map[string]any{"email_address": "a@b.c", "state": "unknown"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kit.list_subscribers",
		Credentials: credentials,
		Input:       map[string]any{"per_page": float64(2000)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.list_tags", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"error":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.list_tags", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kit.list_tags", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
