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

const shotstackTestCredentials = `{"apiKey":"shotstack-secret"}`

func newShotstackTestExecutor(t *testing.T, handler http.HandlerFunc) *shotstackExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShotstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShotstackActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotKey, gotQuery, gotBody string
	executor := newShotstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotQuery = r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if gotPath == "/render" {
			_, _ = w.Write([]byte(`{"response":{"id":"render-1","message":"queued"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"response":{"id":"render-1","status":"done","url":"https://cdn.example/out.mp4","duration":12,"data":{"timeline":1}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "shotstack.render_edit",
		Input:       map[string]any{"edit": map[string]any{"timeline": map[string]any{"tracks": []any{}}}},
		Credentials: shotstackTestCredentials,
	})
	if err != nil {
		t.Fatalf("render_edit: %v", err)
	}
	if gotPath != "/render" || gotKey != "shotstack-secret" || !strings.Contains(gotBody, "timeline") {
		t.Fatalf("path=%s key=%s body=%s", gotPath, gotKey, gotBody)
	}
	if out.(map[string]any)["render"].(map[string]any)["message"] != "queued" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "shotstack.get_render",
		Input:       map[string]any{"id": "render-1", "data": true},
		Credentials: shotstackTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_render: %v", err)
	}
	if gotPath != "/render/render-1" || !strings.Contains(gotQuery, "data=true") {
		t.Fatalf("path=%s query=%s", gotPath, gotQuery)
	}
	render := out.(map[string]any)["render"].(map[string]any)
	if render["status"] != "done" || render["duration"] != float64(12) || render["url"] != "https://cdn.example/out.mp4" {
		t.Fatalf("render=%#v", render)
	}
}

func TestShotstackValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newShotstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid key shotstack-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "shotstack.render_edit", Input: map[string]any{}, Credentials: shotstackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "shotstack.get_render", Credentials: shotstackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "shotstack.get_render", Input: map[string]any{"id": "r1"}, Credentials: shotstackTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "shotstack-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "shotstack.get_render", Input: map[string]any{"id": "r1"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "shotstack.unknown", Credentials: shotstackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
