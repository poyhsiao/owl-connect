package geo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const meituanTestCredentials = `{"apiKey":"secret"}`

func newMeituanTestExecutor(t *testing.T, handler http.HandlerFunc) *MeituanExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &MeituanExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestMeituanQueryTravel(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newMeituanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q, want %q", got, "secret")
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"code":0,"data":"## 北京到上海高铁\n- G1 次列车"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "meituan.query_travel",
		Credentials: meituanTestCredentials,
		Input:       map[string]any{"query": "北京到上海的高铁"},
	})
	if err != nil {
		t.Fatalf("query_travel: %v", err)
	}

	for key, want := range map[string]any{
		"query":       "北京到上海的高铁",
		"city":        "北京",
		"originQuery": "北京到上海的高铁",
		"channel":     "meituan-developer",
	} {
		if request[key] != want {
			t.Errorf("request %s = %#v, want %#v", key, request[key], want)
		}
	}
	if record := out.(map[string]any); record["content"] != "## 北京到上海高铁\n- G1 次列车" {
		t.Errorf("content = %#v", record["content"])
	}
}

func TestMeituanQueryTravelExplicitContext(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newMeituanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"code":0,"data":"ok"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "meituan.query_travel",
		Credentials: meituanTestCredentials,
		Input:       map[string]any{"query": "hotel", "city": "上海", "originQuery": "find a hotel"},
	})
	if err != nil {
		t.Fatalf("query_travel: %v", err)
	}
	if request["city"] != "上海" || request["originQuery"] != "find a hotel" {
		t.Errorf("request = %#v", request)
	}
}

func TestMeituanErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"http rate limited", http.StatusTooManyRequests, `{"msg":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"http unauthorized", http.StatusUnauthorized, `{"msg":"bad token"}`, "provider_error", http.StatusBadGateway},
		{"http bad gateway", http.StatusBadGateway, ``, "provider_error", http.StatusBadGateway},
		{"payload code rate limited", http.StatusOK, `{"code":509,"msg":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"payload code forbidden", http.StatusOK, `{"code":4,"msg":"no access"}`, "provider_error", http.StatusBadGateway},
		{"payload code auth", http.StatusOK, `{"code":1,"msg":"鉴权失败"}`, "provider_error", http.StatusBadGateway},
		{"missing code", http.StatusOK, `{"data":"hello"}`, "provider_error", http.StatusBadGateway},
		{"auth message in content", http.StatusOK, `{"code":0,"data":"invalid access token"}`, "provider_error", http.StatusBadGateway},
		{"missing content", http.StatusOK, `{"code":0,"data":""}`, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newMeituanTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "meituan.query_travel",
				Credentials: meituanTestCredentials,
				Input:       map[string]any{"query": "hello"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestMeituanInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMeituanTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "meituan.query_travel",
		Credentials: meituanTestCredentials,
		Input:       map[string]any{"query": "  "},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "meituan.query_travel",
			Credentials: credentials,
			Input:       map[string]any{"query": "hello"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestMeituanUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newMeituanTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "meituan.other", Credentials: meituanTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
