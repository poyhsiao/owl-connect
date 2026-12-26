package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func newElevenReaderTestExecutor(t *testing.T, handler http.HandlerFunc, stored *[]byte) *elevenreaderExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewElevenReaderExecutor(nil)
	executor.client, executor.v1URL, executor.v2URL = server.Client(), server.URL, server.URL
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, _ string, body []byte, _ string) (*models.FileRecord, error) {
		*stored = append([]byte(nil), body...)
		return &models.FileRecord{ID: 11, Filename: "reader.mp3", Size: int64(len(body))}, nil
	}

	return executor
}

func TestElevenReaderActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var stored []byte
	executor := newElevenReaderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("xi-api-key")
		switch {
		case r.URL.Path == "/user":
			_, _ = io.WriteString(w, `{"user_id":"u1","first_name":"Ada","xi_api_key":"s3cr3t-key"}`)
		case r.URL.Path == "/models":
			_, _ = io.WriteString(w, `{"models":[{"model_id":"m1"}]}`)
		case r.URL.Path == "/voices":
			_, _ = io.WriteString(w, `{"voices":[{"voice_id":"v1","name":"Voice"}],"has_more":false}`)
		case r.URL.Path == "/voices/v1":
			_, _ = io.WriteString(w, `{"voice_id":"v1","name":"Voice"}`)
		case strings.HasPrefix(r.URL.Path, "/text-to-speech/"):
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = io.WriteString(w, "READER-AUDIO")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	}, &stored)

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"elevenreader.get_user_info", nil},
		{"elevenreader.get_models", nil},
		{"elevenreader.search_voices", map[string]any{"pageSize": 5}},
		{"elevenreader.get_voice", map[string]any{"voiceId": "v1", "withSettings": true}},
		{"elevenreader.read_text", map[string]any{"voiceId": "v1", "text": "hello"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKey != "s3cr3t-key" || string(stored) != "READER-AUDIO" {
		t.Fatalf("apiKey=%q stored=%q", apiKey, string(stored))
	}
}

func TestElevenReaderValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newElevenReaderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail":"s3cr3t-key denied"}`)
	}, new([]byte))
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"elevenreader.get_voice", nil},
		{"elevenreader.read_text", map[string]any{"voiceId": "v1"}},
		{"elevenreader.read_text", map[string]any{"text": "hello"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevenreader.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elevenreader.get_user_info", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevenreader.get_user_info", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestElevenReaderProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewElevenReaderProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/user", Credentials: `{"apiKey":"s3cr3t-key"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
