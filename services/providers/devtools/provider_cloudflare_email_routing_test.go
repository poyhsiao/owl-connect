package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCloudflareEmailRoutingActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	success := true
	message := ""
	var lastMethod, lastPath, lastQuery, lastAuth string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		lastAuth = r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if status != http.StatusOK || !success {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"`+message+`"}]}`)
			return
		}
		switch {
		case r.URL.Path == "/user/tokens/verify":
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"token-id","status":"active"}}`)
		case r.URL.Path == "/user":
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"user-id","email":"a@example.com"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones/Z/email/routing/rules":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"r1","enabled":true,"actions":[{"type":"forward"}],"matchers":[{"type":"literal"}]}],"result_info":{"page":1,"per_page":5,"count":1,"total_count":1,"total_pages":1}}`)
		case r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"r2","name":"new"}}`)
		case r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"r1","name":"updated"}}`)
		case r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"r1"}}`)
		case r.URL.Path == "/accounts/A/email/routing/addresses":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"a1","email":"dest@example.com","verified":null}],"result_info":{"page":1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareEmailRoutingExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"cfut_token","accountId":"A","zoneId":"Z"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_email_routing.list_routing_rules",
		Input:       map[string]any{"enabled": true, "page": float64(1), "perPage": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	if lastPath != "/zones/Z/email/routing/rules" || lastQuery != "enabled=true&page=1&per_page=5" || lastAuth != "Bearer cfut_token" {
		t.Fatalf("request = %s?%s auth=%q", lastPath, lastQuery, lastAuth)
	}
	rules := out.(map[string]any)["rules"].([]any)
	if rules[0].(map[string]any)["id"] != "r1" {
		t.Fatalf("rules = %#v", rules)
	}
	info := out.(map[string]any)["resultInfo"].(map[string]any)
	if info["totalCount"] != int64(1) {
		t.Fatalf("resultInfo = %#v", info)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_email_routing.list_routing_rules",
		Input:       map[string]any{"accountId": "A", "zoneId": "Z"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "cloudflare_email_routing.create_routing_rule",
		Input: map[string]any{
			"zoneId": "Z", "name": "new", "enabled": true,
			"actions":  []any{map[string]any{"type": "forward", "value": []any{"dest@example.com"}}},
			"matchers": []any{map[string]any{"type": "literal", "field": "to", "value": "inbox@example.com"}},
		},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create rule: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody["name"] != "new" || len(lastBody["actions"].([]any)) != 1 {
		t.Fatalf("request = %s body=%#v", lastMethod, lastBody)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_email_routing.update_routing_rule",
		Input:       map[string]any{"zoneId": "Z", "ruleId": "r1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_email_routing.delete_routing_rule",
		Input:       map[string]any{"zoneId": "Z", "ruleId": "r1"},
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete = %#v, %v", out, err)
	}

	success, message = false, "zone not found"
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_email_routing.list_destination_addresses",
		Input:       map[string]any{"accountId": "A"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err == nil || err.Error() != "zone not found" {
		t.Fatalf("err = %v", err)
	}
}

func TestCloudflareEmailRoutingIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"denied"}]}`)
			return
		}
		if r.URL.Path == "/user/tokens/verify" {
			if r.Header.Get("authorization") != "Bearer cfut_token" {
				t.Errorf("authorization = %q", r.Header.Get("authorization"))
			}
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"token-id","status":"active"}}`)
			return
		}
		if r.Header.Get("x-auth-key") != "global-key" || r.Header.Get("x-auth-email") != "a@example.com" {
			t.Errorf("global headers = %q, %q", r.Header.Get("x-auth-key"), r.Header.Get("x-auth-email"))
		}
		_, _ = io.WriteString(w, `{"success":true,"result":{"id":"user-id","email":"a@example.com"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareEmailRoutingExecutor{client: server.Client(), apiURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), `{"apiKey":"cfut_token"}`)
	if err != nil || identity != "token-id" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	identity, err = executor.QueryIdentity(context.Background(), `{"apiKey":"global-key","email":"a@example.com"}`)
	if err != nil || identity != "user-id" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	_, err = executor.QueryIdentity(context.Background(), `{"apiKey":"cfat_token"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), `{"apiKey":"cfut_token"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
