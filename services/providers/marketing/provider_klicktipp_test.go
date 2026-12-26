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

func TestKlicktippExecutorSubscriberActions(t *testing.T) {
	t.Parallel()
	const key = "klicktipp-secret-789"
	var requests []string
	status := http.StatusOK
	body := `["https://example.com/welcome"]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.Path+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKlicktippExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klicktipp.signin",
		Credentials: credentials,
		Input:       map[string]any{"email": "a@b.c", "fields": map[string]any{"first_name": "A"}},
	})
	if err != nil {
		t.Fatalf("signin: %v", err)
	}
	if record := out.(map[string]any); len(record["redirect_urls"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[0], `POST /subscriber/signin {"apikey":"`+key+`"`) ||
		!strings.Contains(requests[0], `"email":"a@b.c"`) {
		t.Fatalf("signin request = %q", requests[0])
	}

	body = `[true,true]`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klicktipp.signout",
		Credentials: credentials,
		Input:       map[string]any{"email": "a@b.c"},
	})
	if err != nil {
		t.Fatalf("signout: %v", err)
	}
	if record := out.(map[string]any); record["success"] != true {
		t.Fatalf("out = %#v", out)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klicktipp.signoff",
		Credentials: credentials,
		Input:       map[string]any{"email": "a@b.c"},
	}); err != nil {
		t.Fatalf("signoff: %v", err)
	}
	if !strings.Contains(requests[2], "POST /subscriber/signoff") {
		t.Fatalf("signoff request = %q", requests[2])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klicktipp.signoff", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klicktipp.signin", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klicktipp.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `["slow down"]`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klicktipp.signout",
		Credentials: credentials,
		Input:       map[string]any{"email": "a@b.c"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":100,"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klicktipp.signout",
		Credentials: credentials,
		Input:       map[string]any{"email": "a@b.c"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
