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

const postalyticsTestCredentials = `{"apiKey":"postalytics-secret"}`

func newPostalyticsTestExecutor(t *testing.T, handler http.HandlerFunc) *postalyticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPostalyticsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPostalyticsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"postalytics.list_campaigns", map[string]any{}, "/campaigns", "", `[{"id":1}]`},
		{"postalytics.get_campaign", map[string]any{"campaignId": float64(7)}, "/campaigns/7/details", "", `{"id":7}`},
		{"postalytics.get_campaign_stats", map[string]any{"dropId": float64(9)}, "/campaigns/9", "", `[{"delivered":10}]`},
		{"postalytics.list_contact_lists", map[string]any{}, "/contacts", "", `[{"id":1}]`},
		{"postalytics.list_contacts", map[string]any{"contactListId": float64(3), "limit": float64(20), "start": float64(5)}, "/contacts/3", "limit=20&start=5", `[{"id":1}]`},
		{"postalytics.get_contact", map[string]any{"contactId": float64(4)}, "/contacts/details/4", "", `{"id":4}`},
		{"postalytics.list_templates", map[string]any{}, "/templates", "", `[{"id":1}]`},
		{"postalytics.get_template", map[string]any{"templateId": float64(8)}, "/templates/8", "", `[{"id":8}]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query, auth string
			executor := newPostalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, query, auth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, tc.output)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: postalyticsTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || query != tc.query || !strings.HasPrefix(auth, "Basic ") || out == nil {
				t.Fatalf("%s?%s auth=%q out=%#v", path, query, auth, out)
			}
		})
	}
}

func TestPostalyticsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPostalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"postalytics-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"postalytics.get_campaign", map[string]any{"campaignId": "abc"}},
		{"postalytics.get_campaign", map[string]any{"campaignId": float64(0)}},
		{"postalytics.get_campaign_stats", map[string]any{}},
		{"postalytics.list_contacts", map[string]any{}},
		{"postalytics.get_contact", map[string]any{}},
		{"postalytics.get_template", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: postalyticsTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postalytics.unknown", Credentials: postalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "postalytics.list_campaigns", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postalytics.list_campaigns", Credentials: postalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "postalytics-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPostalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postalytics.list_campaigns", Credentials: postalyticsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
