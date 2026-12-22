package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kagiTestCredentials = `{"apiKey":"secret"}`

func newKagiTestExecutor(t *testing.T, handler http.HandlerFunc) *KagiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &KagiExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKagiSummarize(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newKagiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/summarize" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		for name, want := range map[string]string{
			"Authorization": "Bot secret",
			"Content-Type":  "application/json",
		} {
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"meta":{"request_id":"r1"},"data":{"output":"Summary","tokens":12},"extra":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kagi.summarize",
		Credentials: kagiTestCredentials,
		Input: map[string]any{
			"text":            "hello",
			"engine":          "agnes",
			"target_language": "zh-hant",
			"cache":           false,
		},
	})
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}

	if request["text"] != "hello" || request["engine"] != "agnes" || request["target_language"] != "ZH-HANT" {
		t.Errorf("request = %#v", request)
	}
	if cache, ok := request["cache"].(bool); !ok || cache {
		t.Errorf("cache = %#v, want false", request["cache"])
	}
	if _, ok := request["url"]; ok {
		t.Errorf("request contains url = %#v, want it omitted", request["url"])
	}

	record := out.(map[string]any)
	if record["extra"] != true {
		t.Errorf("extra = %#v, want the envelope preserved", record["extra"])
	}
	data := record["data"].(map[string]any)
	if data["output"] != "Summary" {
		t.Errorf("data = %#v", data)
	}
}

func TestKagiInputValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input map[string]any
	}{
		{"neither url nor text", map[string]any{}},
		{"both url and text", map[string]any{"url": "https://example.test", "text": "hello"}},
		{"unsupported language", map[string]any{"text": "hello", "target_language": "xx"}},
		{"oversized request", map[string]any{"text": strings.Repeat("a", 1000001)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newKagiTestExecutor(t, func(http.ResponseWriter, *http.Request) {
				t.Error("invalid input must not reach the upstream")
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kagi.summarize",
				Credentials: kagiTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestKagiUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":[{"code":429,"msg":"slow down"}]}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":[{"msg":"bad key"}]}`, "provider_error", http.StatusBadGateway},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"error in ok response", http.StatusOK, `{"error":[{"code":"invalid","msg":"key secret rejected"}]}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newKagiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kagi.summarize",
				Credentials: kagiTestCredentials,
				Input:       map[string]any{"text": "hello"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("error %q leaks the api key", err)
			}
		})
	}
}

func TestKagiInvalidResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
	}{
		{"invalid json", `not json`},
		{"missing data", `{"meta":{}}`},
		{"missing output", `{"data":{"tokens":1}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newKagiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kagi.summarize",
				Credentials: kagiTestCredentials,
				Input:       map[string]any{"text": "hello"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestKagiCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newKagiTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "kagi.summarize",
			Credentials: credentials,
			Input:       map[string]any{"text": "hello"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestKagiUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newKagiTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kagi.other", Credentials: kagiTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
