package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const woodpeckerCoTestCredentials = `{"apiKey":"woodpecker-secret"}`

func newWoodpeckerCoTestExecutor(t *testing.T, handler http.HandlerFunc) *woodpeckerCoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWoodpeckerCoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWoodpeckerCoActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotKey, gotQuery string
	executor := newWoodpeckerCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotQuery = r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
		switch r.URL.Path {
		case "/v2/users":
			_, _ = w.Write([]byte(`{"content":[{"id":1,"email":"a@example.com"}],"pagination_data":{"total_elements":1}}`))
		case "/v1/campaign_list":
			if r.URL.Query().Get("id") != "" {
				_, _ = w.Write([]byte(`[{"id":7,"stats":{"opened":3}}]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":7,"name":"Spring"}]`))
		case "/v2/campaigns/7":
			_, _ = w.Write([]byte(`{"id":7,"name":"Spring"}`))
		case "/v1/prospects":
			_, _ = w.Write([]byte(`[{"id":9,"email":"p@example.com"}]`))
		case "/v2/mailboxes":
			_, _ = w.Write([]byte(`[{"id":3,"details":{"email":"m@example.com"}}]`))
		case "/v2/mailboxes/3":
			_, _ = w.Write([]byte(`{"id":3,"details":{"email":"m@example.com"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.list_users", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"page": float64(1), "sort": "id"},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if gotKey != "woodpecker-secret" || gotPath != "/v2/users" || !strings.Contains(gotQuery, "page=1") ||
		len(out.(map[string]any)["users"].([]any)) != 1 {
		t.Fatalf("path=%s key=%s query=%s out=%#v", gotPath, gotKey, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.list_campaigns", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"status": "active"},
	})
	if err != nil || len(out.(map[string]any)["campaigns"].([]any)) != 1 || !strings.Contains(gotQuery, "status=active") {
		t.Fatalf("list_campaigns: err=%v out=%#v query=%s", err, out, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.get_campaign", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"campaign_id": float64(7)},
	})
	if err != nil || gotPath != "/v2/campaigns/7" || out.(map[string]any)["campaign"].(map[string]any)["name"] != "Spring" {
		t.Fatalf("get_campaign: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.get_campaign_statistics", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"campaign_id": float64(7)},
	})
	if err != nil || gotQuery != "id=7" || out.(map[string]any)["statistics"].(map[string]any)["opened"] != float64(3) {
		t.Fatalf("get_campaign_statistics: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.list_prospects", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"ids": []any{"1", "2"}, "contacted": true},
	})
	if err != nil || !strings.Contains(gotQuery, "id=1%2C2") || !strings.Contains(gotQuery, "contacted=true") ||
		len(out.(map[string]any)["prospects"].([]any)) != 1 {
		t.Fatalf("list_prospects: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.list_mailboxes", Credentials: woodpeckerCoTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["mailboxes"].([]any)) != 1 {
		t.Fatalf("list_mailboxes: err=%v out=%#v", err, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.get_mailbox", Credentials: woodpeckerCoTestCredentials,
		Input: map[string]any{"mailbox_id": float64(3)},
	})
	if err != nil || gotPath != "/v2/mailboxes/3" || out.(map[string]any)["mailbox"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("get_mailbox: err=%v path=%s out=%#v", err, gotPath, out)
	}
}

func TestWoodpeckerCoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWoodpeckerCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid key woodpecker-secret"}`))
	})

	for _, action := range []string{"woodpecker_co.get_campaign", "woodpecker_co.get_campaign_statistics"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: woodpeckerCoTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.get_mailbox", Input: map[string]any{"mailbox_id": float64(0)},
		Credentials: woodpeckerCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.list_users", Credentials: woodpeckerCoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "woodpecker-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "woodpecker_co.list_users", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woodpecker_co.unknown", Credentials: woodpeckerCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
