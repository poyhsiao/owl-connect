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

const bouncerTestCredentials = `{"apiKey":"test-key"}`

func newBouncerTestExecutor(t *testing.T, handler http.HandlerFunc) *bouncerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &bouncerExecutor{client: server.Client(), baseURL: server.URL}
}

func TestBouncerVerifyEmail(t *testing.T) {
	t.Parallel()

	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1.1/email/verify" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q", got)
		}
		if r.URL.Query().Get("email") != "a@example.com" || r.URL.Query().Get("timeout") != "30" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"email":"a@example.com","status":"deliverable","reason":"accepted","score":90,"toxic":"no","domain":{"name":"example.com","acceptAll":"no","disposable":"no","free":"yes"},"dns":{"type":"MX","record":"mx.example.com"},"provider":"gmail","toxicity":1}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.verify_email", Credentials: bouncerTestCredentials,
		Input: map[string]any{"email": "a@example.com"},
	})
	if err != nil {
		t.Fatalf("verify_email: %v", err)
	}
	result := out.(map[string]any)
	if result["status"] != "deliverable" || result["score"] != 90 || result["toxic"] != "no" {
		t.Fatalf("result = %#v", result)
	}
	if result["domain"].(map[string]any)["free"] != "yes" || result["toxicity"] != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestBouncerBatchFlow(t *testing.T) {
	t.Parallel()

	var bodies [][]any
	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body []any
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if contentType := r.Header.Get("content-type"); contentType != "application/json" {
				t.Errorf("content-type = %q", contentType)
			}
			_ = json.Unmarshal(raw, &body)
			bodies = append(bodies, body)
		}
		switch r.URL.Path {
		case "/v1.1/email/verify/batch":
			if r.URL.Query().Get("callback") != "https://example.com/cb" {
				t.Errorf("callback = %q", r.URL.Query().Get("callback"))
			}
			_, _ = io.WriteString(w, `{"batchId":"batch-1"}`)
		case "/v1.1/email/verify/batch/batch-1":
			if r.URL.Query().Get("with-stats") != "true" {
				t.Errorf("with-stats = %q", r.URL.Query().Get("with-stats"))
			}
			_, _ = io.WriteString(w, `{"batchId":"batch-1","status":"completed","processed":2,"credits":2,"stats":{"deliverable":1,"risky":0,"undeliverable":1,"unknown":0}}`)
		case "/v1.1/email/verify/batch/batch-1/finish":
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	created, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.create_batch_request", Credentials: bouncerTestCredentials,
		Input: map[string]any{"emails": []any{"a@example.com", "b@example.com"}, "callbackUrl": "https://example.com/cb"},
	})
	if err != nil {
		t.Fatalf("create_batch_request: %v", err)
	}
	if created.(map[string]any)["batchId"] != "batch-1" || created.(map[string]any)["created"] != true {
		t.Fatalf("created = %#v", created)
	}
	if len(bodies[0]) != 2 || bodies[0][0].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("body = %#v", bodies[0])
	}

	status, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.get_batch_status", Credentials: bouncerTestCredentials,
		Input: map[string]any{"batchId": "batch-1", "includeStats": true},
	})
	if err != nil {
		t.Fatalf("get_batch_status: %v", err)
	}
	statusPayload := status.(map[string]any)
	if statusPayload["processed"] != 2 || statusPayload["stats"].(map[string]any)["deliverable"] != 1 {
		t.Fatalf("status = %#v", statusPayload)
	}

	finished, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.finish_batch", Credentials: bouncerTestCredentials,
		Input: map[string]any{"batchId": "batch-1"},
	})
	if err != nil {
		t.Fatalf("finish_batch: %v", err)
	}
	if finished.(map[string]any)["finishRequested"] != true {
		t.Fatalf("finished = %#v", finished)
	}
}

func TestBouncerGetCredits(t *testing.T) {
	t.Parallel()

	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.1/credits" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"credits":42}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.get_credits", Credentials: bouncerTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_credits: %v", err)
	}
	if out.(map[string]any)["credits"] != 42 {
		t.Fatalf("out = %#v", out)
	}
}

func TestBouncerInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing email", "bouncer.verify_email", map[string]any{}},
		{"missing domain", "bouncer.verify_domain", map[string]any{}},
		{"missing emails", "bouncer.verify_emails_batch_sync", map[string]any{}},
		{"non-string email", "bouncer.verify_emails_batch_sync", map[string]any{"emails": []any{1}}},
		{"missing batch id", "bouncer.get_batch_status", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Credentials: bouncerTestCredentials, Input: test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBouncerUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad email"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bouncer.verify_email", Credentials: bouncerTestCredentials,
				Input: map[string]any{"email": "a@example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBouncerInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"email":"a@example.com","status":"maybe","reason":"","score":1,"toxic":"no"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bouncer.verify_email", Credentials: bouncerTestCredentials,
		Input: map[string]any{"email": "a@example.com"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBouncerCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBouncerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bouncer.get_credits", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBouncerUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBouncerExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bouncer.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
