package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vaquillTestCredentials = `{"apiKey":"vaquill-secret"}`

func newVaquillTestExecutor(t *testing.T, handler http.HandlerFunc) *vaquillExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVaquillExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func vaquillCatalogActionIDs(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../catalog/vaquill.json")
	if err != nil {
		t.Fatalf("read vaquill catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode vaquill catalog: %v", err)
	}
	ids := make([]string, 0, len(catalog.Actions))
	for _, action := range catalog.Actions {
		ids = append(ids, action.ID)
	}
	return ids
}

func vaquillTestInput() map[string]any {
	return map[string]any{
		"act_id": "42 USC 1983", "watch_id": "w1", "change_id": "c1", "session_law_id": "sl1",
		"state": "CA", "jurisdiction": "US-CA", "corpusType": "us",
		"webhookUrl": "https://example.com/hook", "channel": "webhook",
		"query": "civil rights", "runs": []any{map[string]any{"inputs": map[string]any{"q": "a"}}},
	}
}

func TestVaquillAllCatalogActions(t *testing.T) {
	t.Parallel()

	ids := vaquillCatalogActionIDs(t)
	if len(ids) != 33 {
		t.Fatalf("vaquill catalog action count = %d, want 33", len(ids))
	}
	executor := newVaquillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer vaquill-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/api/v1/watches/w1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","data":[]}`))
	})

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: id, Credentials: vaquillTestCredentials, Input: vaquillTestInput(),
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestVaquillMainActions(t *testing.T) {
	t.Parallel()

	executor := newVaquillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/api/v1/us/statutes/section/42%20USC%201983" {
			t.Errorf("request = %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"act_id":"42 USC 1983"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vaquill.get_section", Credentials: vaquillTestCredentials,
		Input: map[string]any{"act_id": "42 USC 1983", "state": "CA"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result, ok := out.(map[string]any); !ok || result["act_id"] != "42 USC 1983" {
		t.Fatalf("output = %#v", out)
	}

	resolve := newVaquillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/us/statutes/resolve" || r.URL.Query().Get("state") != "ca" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"act_id":"42 USC 1983"}`))
	})
	if _, err := resolve.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vaquill.resolve_citation", Credentials: vaquillTestCredentials,
		Input: map[string]any{"cite": "42 USC 1983", "state": "CA"},
	}); err != nil {
		t.Fatalf("resolve_citation: %v", err)
	}
}

func TestVaquillValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVaquillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid vaquill-secret and webhook-hook-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.get_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.create_watch", Credentials: vaquillTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.get_section", Credentials: vaquillTestCredentials,
		Input: map[string]any{"act_id": "a/b"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.unknown", Credentials: vaquillTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.get_balance", Credentials: vaquillTestCredentials,
		Input: map[string]any{"webhookSecret": "webhook-hook-secret"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "vaquill-secret") || strings.Contains(err.Error(), "webhook-hook-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVaquillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vaquill.get_balance", Credentials: vaquillTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
