package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const splunkHECTestCredentials = `{"apiKey":"hec-secret","baseUrl":"https://hec.example.com:8088"}`

func newSplunkHECTestExecutor(t *testing.T, handler http.HandlerFunc) *splunkHECExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSplunkHttpEventCollectorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSplunkHECActions(t *testing.T) {
	t.Parallel()
	t.Run("send_event", func(t *testing.T) {
		t.Parallel()
		executor := newSplunkHECTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/services/collector/event" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get("authorization") != "Splunk hec-secret" || r.Header.Get("x-splunk-request-channel") != "ch1" {
				t.Errorf("headers = %v", r.Header)
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"event":"hello"`) || !strings.Contains(string(body), `"index":"main"`) {
				t.Errorf("body = %q", body)
			}
			_, _ = w.Write([]byte(`{"text":"Success","code":0}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "splunk_http_event_collector.send_event",
			Credentials: splunkHECTestCredentials,
			Input:       map[string]any{"event": "hello", "index": "main", "channel": "ch1"},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if out.(map[string]any)["text"] != "Success" {
			t.Fatalf("output = %v", out)
		}
	})
	t.Run("send_raw_event", func(t *testing.T) {
		t.Parallel()
		executor := newSplunkHECTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/services/collector/raw" || r.URL.Query().Get("index") != "main" {
				t.Errorf("request = %s %s", r.Method, r.URL.RequestURI())
			}
			if r.Header.Get("content-type") != "text/plain; charset=utf-8" || r.Header.Get("x-splunk-request-channel") == "" {
				t.Errorf("headers = %v", r.Header)
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "raw line" {
				t.Errorf("body = %q", body)
			}
			_, _ = w.Write([]byte(`{"text":"Success","code":0,"ackID":3}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "splunk_http_event_collector.send_raw_event",
			Credentials: splunkHECTestCredentials,
			Input:       map[string]any{"event": "raw line", "index": "main"},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if out.(map[string]any)["ackID"].(float64) != 3 {
			t.Fatalf("output = %v", out)
		}
	})
}

func TestSplunkHECValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSplunkHECTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"text":"hec-secret invalid","code":4}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "splunk_http_event_collector.send_event", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "splunk_http_event_collector.send_event", Credentials: splunkHECTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "splunk_http_event_collector.send_event", Credentials: splunkHECTestCredentials, Input: map[string]any{"event": "hi"}})
	if err == nil || strings.Contains(err.Error(), "hec-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "splunk_http_event_collector.unknown", Credentials: splunkHECTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
