package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const arcmiraTestCredentials = `{"apiKey":"arc_sk_test"}`

func arcmiraTestExecutor(t *testing.T, handler http.HandlerFunc) *arcmiraExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewArcmiraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	return executor
}

func TestArcmiraActions(t *testing.T) {
	t.Parallel()

	var path, authorization string
	var query url.Values
	executor := arcmiraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, authorization = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = io.WriteString(w, `{"account":{"id":"acct-1","name":"Research"},"scopes":["read"]}`)
		case r.URL.Path == "/v1/entities/resolve":
			_, _ = io.WriteString(w, `{"query":"Ada","confidence":"high","candidates":[]}`)
		case r.URL.Path == "/v1/search":
			_, _ = io.WriteString(w, `{"query":"pricing","returned":0,"chunks":[]}`)
		case r.URL.Path == "/v1/transcripts/abcdefghijk":
			_, _ = io.WriteString(w, `{"state":"ready","quality":"captions","video_id":"abcdefghijk"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.get_account",
		Credentials: arcmiraTestCredentials,
	}); err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if path != "/v1/me" || authorization != "Bearer arc_sk_test" {
		t.Fatalf("request = %s %q", path, authorization)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.resolve_entity",
		Credentials: arcmiraTestCredentials,
		Input:       map[string]any{"q": "Ada", "type": "person", "limit": float64(5)},
	}); err != nil {
		t.Fatalf("resolve_entity: %v", err)
	}
	if query.Get("q") != "Ada" || query.Get("type") != "person" || query.Get("limit") != "5" {
		t.Fatalf("resolve query = %s", query.Encode())
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.search_transcripts",
		Credentials: arcmiraTestCredentials,
		Input: map[string]any{
			"q":      "pricing",
			"kind":   "sponsored,organic",
			"limit":  float64(10),
			"before": "2026-01-01",
		},
	}); err != nil {
		t.Fatalf("search_transcripts: %v", err)
	}
	if query.Get("q") != "pricing" || query.Get("kind") != "sponsored,organic" || query.Get("limit") != "10" || query.Get("before") != "2026-01-01" {
		t.Fatalf("search query = %s", query.Encode())
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.get_transcript",
		Credentials: arcmiraTestCredentials,
		Input: map[string]any{
			"video_id":   "abcdefghijk",
			"quality":    "captions",
			"timestamps": true,
			"start":      float64(12.5),
		},
	}); err != nil {
		t.Fatalf("get_transcript: %v", err)
	}
	if path != "/v1/transcripts/abcdefghijk" {
		t.Fatalf("transcript path = %s", path)
	}
	if query.Get("quality") != "captions" || query.Get("timestamps") != "true" || query.Get("start") != "12.5" || query.Has("video_id") {
		t.Fatalf("transcript query = %s", query.Encode())
	}
}

func TestArcmiraInvalidInput(t *testing.T) {
	t.Parallel()

	executor := arcmiraTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.get_transcript",
		Credentials: arcmiraTestCredentials,
		Input:       map[string]any{"quality": "captions"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcmira.unknown",
		Credentials: arcmiraTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestArcmiraUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		wantCode   string
		wantStatus int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, "provider_error", http.StatusBadGateway},
		{"payment required", http.StatusPaymentRequired, "insufficient_credit", http.StatusPaymentRequired},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, "provider_error", http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := arcmiraTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"error":{"message":"upstream refused"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "arcmira.get_account",
				Credentials: arcmiraTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestArcmiraCredentialAndIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := arcmiraTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream refused"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"account":{"id":"acct-1","name":"Research"},"scopes":["read"]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "arcmira.get_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	identity, err := executor.QueryIdentity(context.Background(), arcmiraTestCredentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if identity != "acct-1" {
		t.Fatalf("identity = %q", identity)
	}

	for _, rejectedStatus := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		status = rejectedStatus
		_, err = executor.QueryIdentity(context.Background(), arcmiraTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	status = http.StatusTooManyRequests
	_, err = executor.QueryIdentity(context.Background(), arcmiraTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	missing := arcmiraTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"account":{"name":"Research"},"scopes":[]}`)
	})
	_, err = missing.QueryIdentity(context.Background(), arcmiraTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
