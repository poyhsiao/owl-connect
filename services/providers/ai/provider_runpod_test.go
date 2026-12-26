package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const runpodTestCredentials = `{"apiKey":"runpod-secret"}`

func newRunpodTestExecutor(t *testing.T, handler http.HandlerFunc) *runpodExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRunpodExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRunpodActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		response   string
	}{
		{
			action: "runpod.list_pods", input: map[string]any{"desiredStatus": "RUNNING", "gpuTypeId": []any{"NVIDIA A100"}},
			wantMethod: http.MethodGet, wantPath: "/pods",
			wantQuery: map[string]string{"desiredStatus": "RUNNING", "gpuTypeId": "NVIDIA A100"},
			response:  `[{"id":"p1","desiredStatus":"RUNNING"}]`,
		},
		{
			action: "runpod.get_pod", input: map[string]any{"podId": "p1", "includeMachine": true},
			wantMethod: http.MethodGet, wantPath: "/pods/p1",
			wantQuery: map[string]string{"includeMachine": "true"},
			response:  `{"id":"p1","name":"dev"}`,
		},
		{
			action: "runpod.stop_pod", input: map[string]any{"podId": "p1"},
			wantMethod: http.MethodPost, wantPath: "/pods/p1/stop",
			response: ``,
		},
		{
			action: "runpod.delete_pod", input: map[string]any{"podId": "p1"},
			wantMethod: http.MethodDelete, wantPath: "/pods/p1",
			response: ``,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRunpodTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer runpod-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: runpodTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "runpod.list_pods":
				if len(result["pods"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected pods: %v", result)
				}
			case "runpod.stop_pod", "runpod.delete_pod":
				if result["success"] != true || result["podId"] != "p1" {
					t.Fatalf("unexpected lifecycle result: %v", result)
				}
			default:
				if result["pod"].(map[string]any)["name"] != "dev" {
					t.Fatalf("unexpected pod: %v", result)
				}
			}
		})
	}
}

func TestRunpodValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRunpodTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"runpod-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "runpod.list_pods", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runpod.get_pod", Credentials: runpodTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runpod.list_pods", Credentials: runpodTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "runpod-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runpod.unknown", Credentials: runpodTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
