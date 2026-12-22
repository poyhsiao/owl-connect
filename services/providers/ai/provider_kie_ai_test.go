package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKieAIExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var downloadBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v1/chat/credit":
			_, _ = io.WriteString(w, `{"code":200,"msg":"success","data":42}`)
		case "/api/v1/common/download-url":
			_ = json.NewDecoder(r.Body).Decode(&downloadBody)
			_, _ = io.WriteString(w, `{"code":200,"msg":"success","data":"https://cdn.example/file"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":404,"msg":"missing"}`)
		}
	})

	executor := NewKieAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kie_ai.get_account_credits",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("get_account_credits: %v", err)
	}
	credits := out.(map[string]any)
	if authorization != "Bearer secret" || credits["credits"] != 42 || credits["message"] != "success" {
		t.Fatalf("credits = %#v, authorization = %q", credits, authorization)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kie_ai.get_download_url",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com/file"},
	})
	if err != nil {
		t.Fatalf("get_download_url: %v", err)
	}
	download := out.(map[string]any)
	if download["downloadUrl"] != "https://cdn.example/file" || download["expiresInSeconds"] != 1200 {
		t.Fatalf("download = %#v", download)
	}
	if downloadBody["url"] != "https://example.com/file" {
		t.Fatalf("body = %#v", downloadBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kie_ai.get_account_credits",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kie_ai.get_download_url",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kie_ai.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr string
	}{
		"invalid input": {status: http.StatusOK, body: `{"code":422,"msg":"bad url"}`, wantErr: "invalid_input"},
		"unauthorized":  {status: http.StatusUnauthorized, body: `{"code":401,"msg":"bad key"}`, wantErr: "provider_error"},
		"rate limited":  {status: http.StatusTooManyRequests, body: `{"code":429,"msg":"slow"}`, wantErr: "rate_limited"},
		"non json":      {status: http.StatusOK, body: "not json", wantErr: "provider_error"},
		"bad data":      {status: http.StatusOK, body: `{"code":200,"msg":"ok","data":"nope"}`, wantErr: "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			executor := NewKieAIExecutor()
			executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kie_ai.get_account_credits",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, tc.wantErr)
		})
	}
}
