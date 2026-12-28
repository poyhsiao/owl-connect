package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newViralLoopsTestExecutor(t *testing.T, handler http.HandlerFunc) *viralLoopsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewViralLoopsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func viralLoopsExecute(executor *viralLoopsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestViralLoopsActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotMethod, gotToken, gotBody, gotQuery string
	executor := newViralLoopsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotToken, gotQuery = r.URL.Path, r.Method, r.Header.Get("apiToken"), r.URL.RawQuery
		body := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(body)
		}
		gotBody = string(body)
		_, _ = w.Write([]byte(`{"campaignName":"Referral"}`))
	})

	const creds = `{"apiKey":"vl-secret"}`
	out, err := viralLoopsExecute(executor, "viral_loops.get_campaign", nil, creds)
	if err != nil {
		t.Fatalf("get_campaign: %v", err)
	}
	if gotPath != "/campaign/data" || gotToken != "vl-secret" || gotMethod != http.MethodGet {
		t.Fatalf("request = %s %s %s", gotMethod, gotPath, gotToken)
	}
	if out.(map[string]any)["campaignName"] != "Referral" {
		t.Fatalf("out = %#v", out)
	}

	out, err = viralLoopsExecute(executor, "viral_loops.get_referrer", map[string]any{"email": "a@b.com"}, creds)
	if err != nil {
		t.Fatalf("get_referrer: %v", err)
	}
	if out.(map[string]any)["result"] == nil || !strings.Contains(gotQuery, "email=a%40b.com") {
		t.Fatalf("out = %#v query=%s", out, gotQuery)
	}

	out, err = viralLoopsExecute(executor, "viral_loops.query_participants", map[string]any{"referrers": []any{"a@b.com"}}, creds)
	if err != nil {
		t.Fatalf("query_participants: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/campaign/participant/query" || !strings.Contains(gotBody, "referrers") {
		t.Fatalf("request = %s %s %s", gotMethod, gotPath, gotBody)
	}
	if out.(map[string]any)["campaignName"] != "Referral" {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct{ action, wantPath string }{
		{"viral_loops.get_campaign_stats", "/campaign/stats"},
		{"viral_loops.get_participant", "/campaign/participant/data"},
		{"viral_loops.get_participant_order", "/campaign/participant/order"},
		{"viral_loops.get_participant_rank", "/campaign/participant/rank"},
		{"viral_loops.list_referrals", "/campaign/participant/referrals"},
	} {
		if _, err := viralLoopsExecute(executor, tc.action, nil, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotPath != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, gotPath, tc.wantPath)
		}
	}
}

func TestViralLoopsErrors(t *testing.T) {
	t.Parallel()
	executor := newViralLoopsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"bad vl-secret"}`))
	})
	_, err := viralLoopsExecute(executor, "viral_loops.get_campaign", nil, `{}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = viralLoopsExecute(executor, "viral_loops.get_campaign", nil, `{"apiKey":"vl-secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vl-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
