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

func fullContactTestExecutor(t *testing.T, handler http.HandlerFunc) *fullContactExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFullContactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fullContactExecute(executor *fullContactExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFullContactEnrichPerson(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var body []byte
	executor := fullContactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"fullName":"Ada Lovelace","location":"London","requestId":"req1"}`)
	})

	out, err := fullContactExecute(executor, "full_contact.enrich_person", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/person.enrich" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	if string(body) != `{"email":"a@b.co"}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["fullName"] != "Ada Lovelace" || out.(map[string]any)["queued"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestFullContactEnrichCompany(t *testing.T) {
	t.Parallel()
	var path string
	var body []byte
	executor := fullContactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, body = r.URL.Path, nil
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"name":"ACME","employees":42}`)
	})

	out, err := fullContactExecute(executor, "full_contact.enrich_company", map[string]any{"domain": "acme.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/company.enrich" || string(body) != `{"domain":"acme.com"}` {
		t.Fatalf("request = %s body=%s", path, body)
	}
	if out.(map[string]any)["name"] != "ACME" || out.(map[string]any)["employees"] != float64(42) {
		t.Fatalf("output = %#v", out)
	}
}

func TestFullContactVerifyActions(t *testing.T) {
	t.Parallel()
	var path string
	executor := fullContactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		switch path {
		case "/verify.match":
			_, _ = io.WriteString(w, `{"email":true}`)
		case "/verify.signals":
			_, _ = io.WriteString(w, `{"emails":[{"email":"a@b.co"}]}`)
		case "/verify.activity":
			_, _ = io.WriteString(w, `{"emails":2}`)
		}
	})

	out, err := fullContactExecute(executor, "full_contact.verify_match", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
	if err != nil || path != "/verify.match" || out.(map[string]any)["email"] != true {
		t.Fatalf("verify_match: path=%s out=%#v err=%v", path, out, err)
	}
	out, err = fullContactExecute(executor, "full_contact.verify_signals", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
	if err != nil || path != "/verify.signals" || len(out.(map[string]any)["emails"].([]any)) != 1 {
		t.Fatalf("verify_signals: path=%s out=%#v err=%v", path, out, err)
	}
	out, err = fullContactExecute(executor, "full_contact.verify_activity", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
	if err != nil || path != "/verify.activity" || out.(map[string]any)["emails"] != float64(2) {
		t.Fatalf("verify_activity: path=%s out=%#v err=%v", path, out, err)
	}
}

func TestFullContactValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := fullContactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"full_contact.enrich_person", nil},
		{"full_contact.enrich_person", map[string]any{"name": map[string]any{"full": "Ada"}}},
		{"full_contact.enrich_company", nil},
	} {
		_, err := fullContactExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := fullContactExecute(executor, "full_contact.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = fullContactExecute(executor, "full_contact.enrich_person", map[string]any{"email": "a@b.co"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"limit"}`, "rate_limited"},
		{http.StatusPaymentRequired, `{"message":"quota"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid email"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fullContactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fullContactExecute(executor, "full_contact.enrich_person", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
