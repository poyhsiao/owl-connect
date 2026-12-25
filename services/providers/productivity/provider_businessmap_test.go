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

const businessmapTestCredentials = `{"apiKey":"secret","accountUrl":"https://acme.kanbanize.com"}`

func businessmapTestExecutor(t *testing.T, handler http.HandlerFunc) *businessmapExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBusinessmapExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func businessmapExecute(executor *businessmapExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestBusinessmapExecutorListWorkspaces(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/workspaces" || r.URL.Query().Get("workspace_ids") != "1,2" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if r.Header.Get("apikey") != "secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		_, _ = io.WriteString(w, `{"data":[{"id":1,"name":"Team"}]}`)
	})

	out, err := businessmapExecute(executor, "businessmap.list_workspaces", map[string]any{"workspace_ids": []any{1, 2}}, businessmapTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	workspaces, _ := result["workspaces"].([]any)
	if len(workspaces) != 1 {
		t.Fatalf("workspaces = %#v", result["workspaces"])
	}
}

func TestBusinessmapExecutorCreateCard(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/cards" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"data":{"card_id":7,"title":"T"}}`)
	})

	out, err := businessmapExecute(executor, "businessmap.create_card", map[string]any{"column_id": 1, "lane_id": 2, "title": "T"}, businessmapTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	card, _ := result["card"].(map[string]any)
	if card["card_id"] != float64(7) {
		t.Fatalf("card = %#v", card)
	}
}

func TestBusinessmapExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cards/404" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"Card not found"}`)
			return
		}
		t.Errorf("unexpected upstream call %s", r.URL.Path)
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"businessmap.get_card", map[string]any{}},
		{"businessmap.get_card", map[string]any{"card_id": 0}},
		{"businessmap.update_board", map[string]any{"board_id": 1}},
		{"businessmap.create_card", map[string]any{"column_id": 1, "lane_id": 2}},
		{"businessmap.create_board", map[string]any{}},
		{"businessmap.create_board", map[string]any{"workspace_id": 0, "name": "Board"}},
		{"businessmap.create_board", map[string]any{"workspace_id": 1}},
	} {
		_, err := businessmapExecute(executor, test.action, test.input, businessmapTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := businessmapExecute(executor, "businessmap.get_card", map[string]any{"card_id": 404}, businessmapTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = businessmapExecute(executor, "businessmap.unknown", nil, businessmapTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBusinessmapExecutorRedactsAPIKeyInUpstreamError(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid apikey secret"}`)
	})

	_, err := businessmapExecute(executor, "businessmap.list_workspaces", nil, businessmapTestCredentials)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("apiKey leaked in error: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBusinessmapExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"boom"}}`)
	})

	_, err := businessmapExecute(executor, "businessmap.list_boards", nil, businessmapTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBusinessmapExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := businessmapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		`{}`,
		`{"apiKey":"secret"}`,
		`{"apiKey":"secret","accountUrl":"https://example.com"}`,
		`not-json`,
	} {
		_, err := businessmapExecute(executor, "businessmap.list_workspaces", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
