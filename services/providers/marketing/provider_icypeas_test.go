package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const icypeasCredentials = `{"apiKey":"icypeas-secret"}`

func newIcypeasTestExecutor(t *testing.T, handler http.HandlerFunc) *icypeasExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIcypeasExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestIcypeasActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPath string
	var gotBody map[string]any
	executor := newIcypeasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		switch gotPath {
		case "/email-search", "/email-verification", "/domain-search":
			_, _ = io.WriteString(w, `{"success":true,"item":{"_id":"s1","status":"pending"},"validationErrors":[]}`)
		case "/bulk-single-searchs/read":
			_, _ = io.WriteString(w, `{"success":true,"items":[{"_id":"s1","status":"done"}],"total":1,"sorts":[]}`)
		case "/reverse-email-lookup":
			_, _ = io.WriteString(w, `{"success":true,"searchId":"s2","status":"done","result":"https://linkedin.com/in/ada"}`)
		default:
			_, _ = io.WriteString(w, `{"subscription":{"plan":"pro"}}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "icypeas.submit_email_search",
		Input:       map[string]any{"domainOrCompany": "example.com", "firstname": "Ada", "custom": map[string]any{"tag": "vip"}},
		Credentials: icypeasCredentials,
	})
	if err != nil || gotAuth != "icypeas-secret" || gotPath != "/email-search" {
		t.Fatalf("submit_email_search = %#v, auth=%q path=%q, %v", out, gotAuth, gotPath, err)
	}
	if gotBody["domainOrCompany"] != "example.com" || gotBody["firstname"] != "Ada" {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["searchId"] != "s1" {
		t.Fatalf("submit result = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "icypeas.submit_email_verification", Input: map[string]any{"email": "a@example.com"},
		Credentials: icypeasCredentials,
	})
	if err != nil || gotPath != "/email-verification" || out.(map[string]any)["searchId"] != "s1" {
		t.Fatalf("submit_email_verification = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "icypeas.submit_domain_scan", Input: map[string]any{"domainOrCompany": "example.com"},
		Credentials: icypeasCredentials,
	})
	if err != nil || gotPath != "/domain-search" || out.(map[string]any)["status"] != "pending" {
		t.Fatalf("submit_domain_scan = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "icypeas.get_search_item", Input: map[string]any{"id": "s1"},
		Credentials: icypeasCredentials,
	})
	if err != nil || gotBody["id"] != "s1" || out.(map[string]any)["total"] != float64(1) {
		t.Fatalf("get_search_item = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "icypeas.reverse_email_lookup", Input: map[string]any{"email": "a@example.com"},
		Credentials: icypeasCredentials,
	})
	if err != nil || out.(map[string]any)["result"] != "https://linkedin.com/in/ada" {
		t.Fatalf("reverse_email_lookup = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "icypeas.get_subscription_information", Input: map[string]any{"email": "a@example.com"},
		Credentials: icypeasCredentials,
	})
	if err != nil || out.(map[string]any)["raw"].(map[string]any)["subscription"].(map[string]any)["plan"] != "pro" {
		t.Fatalf("get_subscription_information = %#v, %v", out, err)
	}
}

func TestIcypeasInputValidation(t *testing.T) {
	t.Parallel()

	executor := newIcypeasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing domain", "icypeas.submit_email_search", map[string]any{}},
		{"custom not object", "icypeas.submit_email_search", map[string]any{"domainOrCompany": "x", "custom": "bad"}},
		{"missing email", "icypeas.submit_email_verification", map[string]any{}},
		{"missing domain scan", "icypeas.submit_domain_scan", map[string]any{}},
		{"missing id", "icypeas.get_search_item", map[string]any{}},
		{"missing reverse email", "icypeas.reverse_email_lookup", map[string]any{}},
		{"missing subscription email", "icypeas.get_subscription_information", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: icypeasCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestIcypeasCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newIcypeasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "icypeas.get_search_item", Input: map[string]any{"id": "s1"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow icypeas-secret"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad icypeas-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"validationErrors":[{"humanReadableMessage":"bad email"}]}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newIcypeasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "icypeas.get_search_item", Input: map[string]any{"id": "s1"}, Credentials: icypeasCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "icypeas-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestIcypeasUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewIcypeasExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "icypeas.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
