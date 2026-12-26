package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eastmoneyCredentials = `{"apiKey":"eastmoney-secret"}`

func newEastmoneyTestExecutor(t *testing.T, handler http.HandlerFunc) *EastmoneyMiaoxiangExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &EastmoneyMiaoxiangExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestEastmoneyMiaoxiangActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		body    string
		payload string
	}{
		{
			name: "query financial data", action: "eastmoney_miaoxiang.query_financial_data",
			input: map[string]any{"query": "营业收入"}, path: "/api/claw/query",
			body: `{"query":"营业收入"}`, payload: `{"status":0,"success":true,"data":{"rows":[]}}`,
		},
		{
			name: "search news", action: "eastmoney_miaoxiang.search_news",
			input: map[string]any{"keyword": "AI"}, path: "/api/claw/news-search",
			body: `{"keyword":"AI"}`, payload: `{"status":0,"success":true,"data":{"items":[]}}`,
		},
		{
			name: "screen stocks", action: "eastmoney_miaoxiang.screen_stocks",
			input: map[string]any{"toolQuery": "PE < 20"}, path: "/api/claw/stock-screen",
			body:    `{"pageNo":1,"pageSize":20,"toolQuery":"PE < 20"}`,
			payload: `{"status":0,"success":true,"data":{"code":"100","result":[]}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newEastmoneyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("apikey") != "eastmoney-secret" {
					t.Errorf("apikey = %q", r.Header.Get("apikey"))
				}
				var got, want any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Errorf("decode: %v", err)
				}
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Fatal(err)
				}
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(want)
				if string(gotJSON) != string(wantJSON) {
					t.Errorf("body = %s, want %s", gotJSON, wantJSON)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: eastmoneyCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out.(map[string]any)["status"] != float64(0) {
				t.Fatalf("out = %#v", out)
			}
		})
	}
}

func TestEastmoneyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEastmoneyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"status":429,"message":"slow eastmoney-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"eastmoney_miaoxiang.query_financial_data", map[string]any{"query": ""}},
		{"eastmoney_miaoxiang.search_news", map[string]any{"keyword": 123}},
		{"eastmoney_miaoxiang.screen_stocks", map[string]any{"toolQuery": ""}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: eastmoneyCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "eastmoney_miaoxiang.query_financial_data", Credentials: credentials,
			Input: map[string]any{"query": "x"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eastmoney_miaoxiang.query_financial_data", Credentials: eastmoneyCredentials,
		Input: map[string]any{"query": "x"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "eastmoney-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":500,"message":"failed eastmoney-secret"}`))
	})
	errorExecutor := &EastmoneyMiaoxiangExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eastmoney_miaoxiang.query_financial_data", Credentials: eastmoneyCredentials,
		Input: map[string]any{"query": "x"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "eastmoney-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "eastmoney_miaoxiang.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
