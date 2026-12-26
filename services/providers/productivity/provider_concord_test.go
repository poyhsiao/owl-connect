package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const concordTestCredentials = `{"apiKey":"conc_secret"}`

func newConcordTestExecutor(t *testing.T, handler http.HandlerFunc) *ConcordExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConcordExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConcordActions(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotKey string
	executor := newConcordTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotKey = r.Header.Get("X-API-KEY")
		if r.URL.Path == "/user/me/organizations" {
			_, _ = io.WriteString(w, `{"organizations":[{"id":1}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":1,"name":"Org"}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
	}{
		{"concord.get_current_user", nil, "/user/me"},
		{"concord.list_organizations", nil, "/user/me/organizations"},
		{"concord.get_organization", map[string]any{"organizationId": float64(1)}, "/organizations/1"},
		{"concord.list_folders", map[string]any{"organizationId": float64(1)}, "/user/me/organizations/1/folders"},
		{"concord.list_agreements", map[string]any{
			"organizationId": float64(1), "statuses": []any{"signed", "active"},
			"page": float64(2), "tagIds": []any{float64(3)}, "isInboxed": true,
		}, "/user/me/organizations/1/agreements?isInboxed=true&page=2&statuses=signed&statuses=active&tagIds=3"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: concordTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if uris[len(uris)-1] != tc.wantURI {
			t.Fatalf("%s uri = %q, want %q", tc.actionID, uris[len(uris)-1], tc.wantURI)
		}
	}
	if gotKey != "conc_secret" {
		t.Fatalf("X-API-KEY = %q", gotKey)
	}
}

func TestConcordErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newConcordTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/me":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad conc_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"restCode":"RATE_LIMITED"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "concord.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "concord.list_agreements", Input: map[string]any{"organizationId": float64(1)}, Credentials: concordTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "concord.get_organization", Input: map[string]any{}, Credentials: concordTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "concord.get_current_user", Credentials: concordTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "conc_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "concord.get_organization", Input: map[string]any{"organizationId": float64(1)}, Credentials: concordTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
