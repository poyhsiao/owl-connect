package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const qqmusicTestCredentials = `{"apiKey":"qqmusic-secret"}`

func newQqmusicTestExecutor(t *testing.T, handler http.HandlerFunc) *qqmusicExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQqmusicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQqmusicActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantPath   string
		wantParams map[string]any
	}{
		{action: "qqmusic.search", input: map[string]any{"keyword": "hello"}, wantPath: "/discover/search", wantParams: map[string]any{"type": "0", "keyword": "hello"}},
		{action: "qqmusic.get_daily_mix", wantPath: "/discover/daily-mix"},
		{action: "qqmusic.get_radio", wantPath: "/discover/radio"},
		{action: "qqmusic.list_ai_playlists", wantPath: "/discover/ai-playlists", wantParams: map[string]any{"reqType": "all"}},
		{action: "qqmusic.list_charts", wantPath: "/charts"},
		{action: "qqmusic.get_chart", input: map[string]any{"chartId": "1"}, wantPath: "/charts/detail"},
		{action: "qqmusic.get_playlist", input: map[string]any{"playlistId": "p1"}, wantPath: "/playlists/detail"},
		{action: "qqmusic.get_listening_report", input: map[string]any{"timeKey": "w"}, wantPath: "/me/report", wantParams: map[string]any{"timeKey": "w"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newQqmusicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer qqmusic-secret" {
					t.Errorf("authorization = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				comm, ok := body["comm"].(map[string]any)
				if !ok || comm["skill_version"] != "0.0.3" {
					t.Errorf("comm = %#v", body["comm"])
				}
				params, _ := body["params"].(map[string]any)
				for key, want := range tc.wantParams {
					if params[key] != want {
						t.Errorf("params[%s] = %v, want %v", key, params[key], want)
					}
				}
				_, _ = w.Write([]byte(`{"ret":0,"sub_ret":0,"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qqmusicTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestQqmusicValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQqmusicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ret":100,"msg":"qqmusic-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qqmusic.search", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qqmusic.search", Credentials: qqmusicTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qqmusic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qqmusic.unknown", Credentials: qqmusicTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQqmusicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qqmusic.search", Credentials: qqmusicTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
