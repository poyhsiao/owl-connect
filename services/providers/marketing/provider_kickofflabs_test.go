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

func TestKickofflabsExecutorCampaigns(t *testing.T) {
	t.Parallel()
	const key = "kickoff-secret-123"
	var paths []string
	status := http.StatusOK
	body := `[{"id":11,"name":"Launch","lead_count":7}]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKickofflabsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kickofflabs.list_campaigns",
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	if record := out.(map[string]any); len(record["campaigns"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if paths[0] != "/campaigns?api_key="+key {
		t.Fatalf("path = %q", paths[0])
	}

	body = `[{"id":3,"text":"Share"}]`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kickofflabs.list_campaign_actions",
		Credentials: credentials,
		Input:       map[string]any{"campaignId": float64(42)},
	})
	if err != nil {
		t.Fatalf("list_campaign_actions: %v", err)
	}
	if record := out.(map[string]any); len(record["actions"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if paths[1] != "/42/actions?api_key="+key {
		t.Fatalf("path = %q", paths[1])
	}

	body = `{"leads":{"total":7}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kickofflabs.get_campaign_stats",
		Credentials: credentials,
		Input:       map[string]any{"campaignId": float64(42)},
	})
	if err != nil {
		t.Fatalf("get_campaign_stats: %v", err)
	}
	if record := out.(map[string]any); record["leads"] == nil {
		t.Fatalf("out = %#v", out)
	}
	if paths[2] != "/42/stats?api_key="+key {
		t.Fatalf("path = %q", paths[2])
	}

	for _, input := range []map[string]any{nil, {"campaignId": "x"}, {"campaignId": float64(0)}} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    "kickofflabs.get_campaign_stats",
			Credentials: credentials,
			Input:       input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kickofflabs.list_campaigns", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kickofflabs.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kickofflabs.list_campaigns", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"invalid `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kickofflabs.list_campaigns", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}

	status, body = http.StatusOK, `{"not":"an array"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kickofflabs.list_campaigns", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
