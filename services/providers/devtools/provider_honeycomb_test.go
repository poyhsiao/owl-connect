package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHoneycombActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hc-key"
	var markerBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Honeycomb-Team"); got != secret {
			t.Errorf("x-honeycomb-team = %q", got)
		}
		if r.Method == "POST" {
			_ = json.NewDecoder(r.Body).Decode(&markerBody)
		}
		switch {
		case r.URL.Path == "/1/auth":
			_, _ = w.Write([]byte(`{"id":"key-1","type":"ingest","team":{"name":"Team","slug":"team"},"environment":{"name":"Prod","slug":"prod"}}`))
		case r.URL.Path == "/1/datasets":
			_, _ = w.Write([]byte(`[{"name":"Main","slug":"main"}]`))
		case r.URL.Path == "/1/markers/dataset-1" && r.Method == "GET":
			_, _ = w.Write([]byte(`[{"id":"m1","message":"deploy"}]`))
		case r.URL.Path == "/1/markers/dataset-1" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"id":"m2","message":"deploy"}`))
		case r.URL.Path == "/1/boards":
			_, _ = w.Write([]byte(`[{"id":"b1","name":"Board","links":{"board_url":"https://ui.honeycomb.io/b1"}}]`))
		case r.URL.Path == "/1/boards/b1":
			_, _ = w.Write([]byte(`{"id":"b1","name":"Board","tags":[{"name":"prod"}]}`))
		default:
			_, _ = w.Write([]byte(`{"name":"Main","slug":"main"}`))
		}
	})
	executor := NewHoneycombExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeycomb.create_marker", Credentials: creds,
		Input: map[string]any{"datasetSlug": "dataset-1", "message": "deploy", "type": "deployment", "startTime": 100},
	})
	if err != nil {
		t.Fatalf("create_marker: %v", err)
	}
	if markerBody["start_time"] != float64(100) || markerBody["type"] != "deployment" {
		t.Fatalf("markerBody = %#v", markerBody)
	}
	if out.(map[string]any)["marker"].(map[string]any)["id"] != "m2" {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"get_auth", map[string]any{}, "authorization"},
		{"list_datasets", map[string]any{}, "datasets"},
		{"get_dataset", map[string]any{"datasetSlug": "main"}, "dataset"},
		{"list_markers", map[string]any{"datasetSlug": "dataset-1"}, "markers"},
		{"list_boards", map[string]any{}, "boards"},
		{"get_board", map[string]any{"boardId": "b1"}, "board"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeycomb." + tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Errorf("%s missing %s", tc.action, tc.key)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_dataset", map[string]any{}},
		{"create_marker", map[string]any{"datasetSlug": "dataset-1"}},
		{"get_board", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeycomb." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeycomb.get_auth"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeycomb.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHoneycombErrorAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hc-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Bad ` + secret + `"}`))
	})
	executor := NewHoneycombExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeycomb.get_auth", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rate limit"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeycomb.get_auth", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
