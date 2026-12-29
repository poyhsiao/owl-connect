package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const segmentTestCredentials = `{"apiKey":"segment-secret"}`

func newSegmentTestExecutor(t *testing.T, handler http.HandlerFunc) *segmentExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSegmentExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSegmentActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"segment.identify", map[string]any{"userId": "U1"}},
		{"segment.track", map[string]any{"userId": "U1", "event": "Clicked"}},
		{"segment.page", map[string]any{"anonymousId": "A1"}},
		{"segment.screen", map[string]any{"userId": "U1"}},
		{"segment.group", map[string]any{"userId": "U1", "groupId": "G1"}},
		{"segment.alias", map[string]any{"userId": "U1", "previousId": "A1"}},
		{"segment.batch", map[string]any{"batch": []any{map[string]any{"type": "identify", "userId": "U1"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSegmentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/"+strings.TrimPrefix(tc.action, "segment.") {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if body["writeKey"] != "segment-secret" {
					t.Errorf("writeKey = %v", body["writeKey"])
				}
				_, _ = w.Write([]byte(`{"success":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: segmentTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if record["accepted"] != true || record["status"] != 200 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSegmentValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSegmentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"segment-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.track", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.batch", Credentials: segmentTestCredentials, Input: map[string]any{"batch": "not-array"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.batch", Credentials: segmentTestCredentials, Input: map[string]any{"batch": []any{map[string]any{"type": "track", "userId": "U1"}}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.batch", Credentials: segmentTestCredentials, Input: map[string]any{"batch": []any{map[string]any{"type": "identify", "userId": "U1"}}}})
	if err == nil || strings.Contains(err.Error(), "segment-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.unknown", Credentials: segmentTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSegmentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "segment.identify", Credentials: segmentTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
