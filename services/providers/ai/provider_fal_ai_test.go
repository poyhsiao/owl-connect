package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const falAiTestCredentials = `{"apiKey":"secret-fal-key"}`

func newFalAiTestExecutor(t *testing.T, handler http.HandlerFunc) *falAiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFalAiExecutor()
	executor.client, executor.platformURL, executor.queueURL = server.Client(), server.URL, server.URL
	parsed, _ := url.Parse(server.URL)
	executor.queueAuthority, executor.queueScheme = parsed.Host, parsed.Scheme

	return executor
}

func TestFalAiPlatformActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"fal_ai.get_models", map[string]any{"q": "flux", "limit": float64(5), "endpointId": []any{"m1"}}, http.MethodGet, "/v1/models", url.Values{"q": {"flux"}, "limit": {"5"}, "endpoint_id": {"m1"}}, nil},
		{"fal_ai.get_pricing", map[string]any{"endpointId": []any{"m1"}}, http.MethodGet, "/v1/models/pricing", url.Values{"endpoint_id": {"m1"}}, nil},
		{"fal_ai.estimate_pricing", map[string]any{"estimateType": "unit", "endpoints": map[string]any{"m1": float64(2)}}, http.MethodPost, "/v1/models/pricing/estimate", nil, map[string]any{"estimate_type": "unit"}},
		{"fal_ai.get_jwks", nil, http.MethodGet, "/.well-known/jwks.json", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newFalAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"total_cost":1.5,"currency":"USD"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: falAiTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Key secret-fal-key" {
				t.Errorf("request = %s %s auth=%q, want %s %s", gotMethod, gotPath, gotAuth, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if strings.Join(gotQuery[key], ",") != strings.Join(want, ",") {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestFalAiQueueActions(t *testing.T) {
	t.Parallel()

	var base string
	var gotStatusQuery url.Values
	var gotCancelMethod string
	executor := newFalAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/fal-ai/flux/schnell":
			_, _ = fmt.Fprintf(w, `{"request_id":"req1","status":"IN_QUEUE","status_url":"%s/status/req1","response_url":"%s/response/req1","cancel_url":"%s/cancel/req1"}`, base, base, base)
		case r.URL.Path == "/status/req1":
			gotStatusQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"status":"COMPLETED","response_url":"`+base+`/response/req1"}`)
		case r.URL.Path == "/status/req1/stream":
			_, _ = io.WriteString(w, "data: {\"status\":\"IN_QUEUE\"}\n\ndata: {\"status\":\"COMPLETED\",\"response_url\":\""+base+"/response/req1\"}\n\n")
		case r.URL.Path == "/response/req1":
			_, _ = io.WriteString(w, `{"images":[{"url":"https://example.com/a.png"}]}`)
		case r.URL.Path == "/cancel/req1":
			gotCancelMethod = r.Method
			_, _ = io.WriteString(w, `{"status":"CANCELLED"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"not found"}`)
		}
	})
	parsed, _ := url.Parse(executor.queueURL)
	base = parsed.Scheme + "://" + parsed.Host

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fal_ai.submit_queue_request",
		Input:       map[string]any{"modelId": "fal-ai/flux/schnell", "input": map[string]any{"prompt": "cat"}},
		Credentials: falAiTestCredentials,
	})
	if err != nil {
		t.Fatalf("submit_queue_request: %v", err)
	}
	if out.(map[string]any)["requestId"] != "req1" {
		t.Fatalf("submit output = %#v", out)
	}
	statusURL := out.(map[string]any)["statusUrl"].(string)
	responseURL := out.(map[string]any)["responseUrl"].(string)
	cancelURL := out.(map[string]any)["cancelUrl"].(string)

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.queue_get_status", Input: map[string]any{"statusUrl": statusURL, "logs": float64(1)}, Credentials: falAiTestCredentials,
	}); err != nil {
		t.Fatalf("queue_get_status: %v", err)
	}
	if gotStatusQuery.Get("logs") != "1" {
		t.Errorf("status query = %v", gotStatusQuery)
	}

	streamOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.queue_get_status_stream", Input: map[string]any{"statusUrl": statusURL}, Credentials: falAiTestCredentials,
	})
	if err != nil {
		t.Fatalf("queue_get_status_stream: %v", err)
	}
	if streamOut.(map[string]any)["finalStatus"] != "COMPLETED" {
		t.Errorf("stream output = %#v", streamOut)
	}

	resultOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.get_queue_request_result", Input: map[string]any{"responseUrl": responseURL}, Credentials: falAiTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_queue_request_result: %v", err)
	}
	if resultOut.(map[string]any)["status"] != "COMPLETED" {
		t.Errorf("result output = %#v", resultOut)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.cancel_queue_request", Input: map[string]any{"cancelUrl": cancelURL}, Credentials: falAiTestCredentials,
	}); err != nil {
		t.Fatalf("cancel_queue_request: %v", err)
	}
	if gotCancelMethod != http.MethodPut {
		t.Errorf("cancel method = %q", gotCancelMethod)
	}
}

func TestFalAiValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newFalAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.submit_queue_request", Input: map[string]any{"modelId": "../evil"}, Credentials: falAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.queue_get_status", Input: map[string]any{"statusUrl": "https://evil.example.com/status"}, Credentials: falAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.estimate_pricing", Input: map[string]any{}, Credentials: falAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.get_models", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.unknown", Credentials: falAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newFalAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"invalid secret-fal-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "fal_ai.get_models", Credentials: falAiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-fal-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
