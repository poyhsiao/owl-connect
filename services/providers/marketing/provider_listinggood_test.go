package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const listinggoodTestCredentials = `{"apiKey":"lg-secret"}`

func newListinggoodTestExecutor(t *testing.T, handler http.HandlerFunc) *listinggoodExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewListinggoodExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestListinggoodActions(t *testing.T) {
	t.Parallel()

	executor := newListinggoodTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer lg-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/free-check":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["marketplace"] != "US" || body["lang"] != "en" || body["text"] != "shoe" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"score":90}`)
		case "/compliance-check", "/fill-from-sentence":
			_, _ = io.WriteString(w, `{"ok":true}`)
		case "/generate":
			_, _ = io.WriteString(w, `{"task_id":"t1"}`)
		case "/task/t1":
			if r.Method != http.MethodGet {
				t.Errorf("method=%s", r.Method)
			}
			_, _ = io.WriteString(w, `{"status":"done","title":"Shoe"}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"listinggood.ai_readiness_check", "listinggood.compliance_check", "listinggood.fill_from_sentence",
		"listinggood.generate_listing", "listinggood.get_task",
	} {
		input := map[string]any{}
		switch action {
		case "listinggood.ai_readiness_check", "listinggood.compliance_check", "listinggood.fill_from_sentence":
			input["text"] = "shoe"
		case "listinggood.generate_listing":
			input["cn_name"] = "鞋"
			input["sku"] = "SKU-1"
			input["marketplaces"] = []any{"US"}
		case "listinggood.get_task":
			input["task_id"] = "t1"
		}
		if action == "listinggood.fill_from_sentence" {
			input["sentence"] = "a shoe"
			delete(input, "text")
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: listinggoodTestCredentials,
		})
		if err != nil {
			t.Errorf("%s: %v", action, err)
		}
		if action == "listinggood.get_task" && out.(map[string]any)["status"] != "succeeded" {
			t.Errorf("task status=%#v", out)
		}
	}
}

func TestListinggoodInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newListinggoodTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error_en":"oops lg-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listinggood.ai_readiness_check", Credentials: listinggoodTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listinggood.get_task", Credentials: listinggoodTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listinggood.ai_readiness_check", Input: map[string]any{"text": "shoe"}, Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listinggood.ai_readiness_check", Input: map[string]any{"text": "shoe"}, Credentials: listinggoodTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lg-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
