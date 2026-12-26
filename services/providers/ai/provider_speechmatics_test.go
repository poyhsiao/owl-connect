package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const speechmaticsTestCredentials = `{"apiKey":"speechmatics-secret","defaultRegion":"eu1"}`

func newSpeechmaticsTestExecutor(t *testing.T, handler http.HandlerFunc) *speechmaticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSpeechmaticsExecutor()
	executor.client = server.Client()
	executor.hosts = map[string]string{"eu1": server.URL}
	return executor
}

func TestSpeechmaticsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		body                 string
	}{
		{"speechmatics.submit_transcription", http.MethodPost, "/v2/jobs", map[string]any{"mediaUrl": "https://example.com/a.wav", "language": "en"}, `"type":"transcription"`},
		{"speechmatics.get_transcription_job", http.MethodGet, "/v2/jobs/job1", map[string]any{"jobId": "job1"}, ""},
		{"speechmatics.get_transcript", http.MethodGet, "/v2/jobs/job1/transcript?format=txt", map[string]any{"jobId": "job1", "format": "txt"}, ""},
		{"speechmatics.get_service_capabilities", http.MethodGet, "/v1/discovery/features", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSpeechmaticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.URL.Path != "/v1/discovery/features" && r.Header.Get("authorization") != "Bearer speechmatics-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != "" {
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Errorf("ParseMultipartForm: %v", err)
					} else if config := r.FormValue("config"); !strings.Contains(config, tc.body) {
						t.Errorf("config = %q, want %q", config, tc.body)
					}
				}
				if strings.HasSuffix(r.URL.Path, "/transcript") {
					w.Header().Set("content-type", "text/plain")
					_, _ = w.Write([]byte("hello world"))
					return
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"job":{"id":"job1"},"capabilities":{"transcription":true}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: speechmaticsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestSpeechmaticsDeploymentsAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSpeechmaticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"speechmatics-secret rejected"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "speechmatics.list_deployments", Credentials: speechmaticsTestCredentials, Input: map[string]any{"mode": "realtime"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	deployments := out.(map[string]any)["deployments"].([]speechmaticsDeployment)
	if len(deployments) != 3 {
		t.Fatalf("realtime deployments = %d, want 3", len(deployments))
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speechmatics.list_deployments", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speechmatics.submit_transcription", Credentials: speechmaticsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speechmatics.get_transcription_job", Credentials: speechmaticsTestCredentials, Input: map[string]any{"jobId": "job1"}})
	if err == nil || strings.Contains(err.Error(), "speechmatics-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speechmatics.unknown", Credentials: speechmaticsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
