package security

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers"
)

func TestGreyNoiseExecutorLookupAndBenign404(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"ip":"8.8.8.8","noise":true,"riot":false,"classification":"benign","message":"ok"}`
	server := providers.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/community/8.8.8.8" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewGreyNoiseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "8.8.8.8"}},
	)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if record, _ := out.(map[string]any); record["classification"] != "benign" {
		t.Fatalf("out = %#v", out)
	}

	status, body = http.StatusNotFound, `{"ip":"8.8.8.8","noise":false,"riot":false}`
	out, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "8.8.8.8"}},
	)
	if err != nil {
		t.Fatalf("benign 404: %v", err)
	}
	if record, _ := out.(map[string]any); record["message"] == "" {
		t.Fatalf("missing default message: %#v", out)
	}

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "example.com"}},
	)
	providers.AssertRuntimeCode(t, err, "invalid_input")
}
