package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const metasoTestCredentials = `{"apiKey":"metaso-secret"}`

func TestMetasoExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetasoExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `{"results":[{"title":"doc"}]}`
	out, err := execute("metaso.search", metasoTestCredentials, map[string]any{"q": "go", "scope": "webpage", "size": 3})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/search" || lastRequest.Header.Get("Authorization") != "Bearer metaso-secret" {
		t.Fatalf("search = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if !strings.Contains(lastBody, `"q":"go"`) || !strings.Contains(lastBody, `"size":3`) {
		t.Fatalf("search body = %s", lastBody)
	}
	result, _ := out.(map[string]any)
	if len(result["results"].([]any)) != 1 {
		t.Fatalf("search = %#v", result)
	}

	status, body = http.StatusOK, "# Title\n"
	out, err = execute("metaso.read_webpage", metasoTestCredentials, map[string]any{
		"url": server.URL + "/page", "format": "markdown",
	})
	if err != nil {
		t.Fatalf("read_webpage markdown: %v", err)
	}
	if lastRequest.URL.Path != "/reader" || !strings.Contains(lastBody, `"format":"markdown"`) {
		t.Fatalf("read_webpage = %s %s", lastRequest.URL.Path, lastBody)
	}
	if out != "# Title\n" {
		t.Fatalf("read_webpage markdown = %#v", out)
	}

	status, body = http.StatusOK, `{"title":"Doc"}`
	out, err = execute("metaso.read_webpage", metasoTestCredentials, map[string]any{
		"url": server.URL + "/page", "format": "json",
	})
	if err != nil {
		t.Fatalf("read_webpage json: %v", err)
	}
	if out.(map[string]any)["title"] != "Doc" {
		t.Fatalf("read_webpage json = %#v", out)
	}

	status, body = http.StatusOK, `{"choices":[{"message":{"content":"hello"}}]}`
	if _, err := execute("metaso.create_chat_completion", metasoTestCredentials, map[string]any{"message": "hi"}); err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}
	if lastRequest.URL.Path != "/chat/completions" || !strings.Contains(lastBody, `"stream":false`) {
		t.Fatalf("create_chat_completion = %s %s", lastRequest.URL.Path, lastBody)
	}

	status, body = http.StatusOK, "data: {\"choices\":[{\"delta\":{\"content\":\"A\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"B\"}}]}\n\n"
	out, err = execute("metaso.create_chat_completion_stream", metasoTestCredentials, map[string]any{"message": "hi"})
	if err != nil {
		t.Fatalf("create_chat_completion_stream: %v", err)
	}
	result, _ = out.(map[string]any)
	if result["combinedContent"] != "AB" || len(result["chunks"].([]map[string]any)) != 2 {
		t.Fatalf("create_chat_completion_stream = %#v", result)
	}
	if !strings.Contains(lastBody, `"stream":true`) {
		t.Fatalf("stream body = %s", lastBody)
	}

	status, body = http.StatusUnauthorized, `{"errCode":2005,"errMsg":"invalid key metaso-secret"}`
	_, err = execute("metaso.search", metasoTestCredentials, map[string]any{"q": "go"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "metaso-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"errMsg":"slow"}`
	_, err = execute("metaso.search", metasoTestCredentials, map[string]any{"q": "go"})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("metaso.search", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("metaso.search", metasoTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metaso.search", metasoTestCredentials, map[string]any{"q": "go", "scope": "invalid"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metaso.read_webpage", metasoTestCredentials, map[string]any{"url": server.URL + "/page", "format": "xml"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("metaso.create_chat_completion", metasoTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
