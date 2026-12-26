package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const leverTestCredentials = `{"apiKey":"lever-secret"}`

func newLeverTestExecutor(t *testing.T, handler http.HandlerFunc) *leverExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLeverExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLeverActions(t *testing.T) {
	t.Parallel()

	executor := newLeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("lever-secret:"))
		if r.Header.Get("authorization") != wantAuth {
			t.Errorf("authorization=%q want %q", r.Header.Get("authorization"), wantAuth)
		}
		switch {
		case r.URL.Path == "/postings":
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"p1","text":"Engineer"}],"hasNext":true,"next":"5"}`)
		case r.URL.Path == "/postings/p1":
			_, _ = io.WriteString(w, `{"data":{"id":"p1","text":"Engineer"}}`)
		case r.URL.Path == "/opportunities":
			if r.URL.Query().Get("stage_id") != "s1" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"o1"}],"hasNext":false}`)
		case r.URL.Path == "/opportunities/o1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"id":"o1"}}`)
		case r.URL.Path == "/opportunities/o1/notes" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"n1"}]}`)
		case r.URL.Path == "/opportunities/o1/notes" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["value"] != "hello" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"data":{"id":"n2","value":"hello"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"lever.list_postings", "lever.get_posting", "lever.list_opportunities",
		"lever.get_opportunity", "lever.list_opportunity_notes", "lever.create_opportunity_note",
	} {
		input := map[string]any{}
		switch action {
		case "lever.list_postings":
			input["limit"] = float64(5)
		case "lever.list_opportunities":
			input["stageId"] = "s1"
		case "lever.get_posting":
			input["postingId"] = "p1"
		case "lever.get_opportunity":
			input["opportunityId"] = "o1"
		case "lever.list_opportunity_notes":
			input["opportunityId"] = "o1"
		case "lever.create_opportunity_note":
			input["opportunityId"] = "o1"
			input["value"] = "hello"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: leverTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLeverInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"lever-secret leaked"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lever.list_opportunity_notes", Input: map[string]any{}, Credentials: leverTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lever.create_opportunity_note", Input: map[string]any{"opportunityId": "o1"}, Credentials: leverTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lever.list_postings", Credentials: `{"apiKey":""}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lever.list_postings", Credentials: leverTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lever-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
