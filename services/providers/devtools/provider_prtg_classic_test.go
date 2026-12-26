package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const prtgTestCredentials = `{"apiKey":"prtg-secret","instanceUrl":"https://prtg.example.com"}`

func newPrtgTestExecutor(t *testing.T, handler http.HandlerFunc) *prtgClassicExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPrtgClassicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api"
	return executor
}

func TestPrtgClassicActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		want   map[string]string
	}{
		{
			"prtg_classic.list_sensors",
			map[string]any{"count": 10, "start": 0, "objectId": 1, "filterStatus": []any{1, 3}, "filterTags": "prod", "sortBy": "status", "sortDescending": true},
			map[string]string{
				"content":       "sensors",
				"count":         "10",
				"start":         "0",
				"id":            "1",
				"filter_status": "",
				"filter_tags":   "@tag(prod)",
				"sortby":        "-status",
				"apitoken":      "prtg-secret",
			},
		},
		{
			"prtg_classic.list_devices",
			map[string]any{"filterHost": "10.0.0.1", "filterDevice": "srv", "sortBy": "device"},
			map[string]string{
				"content":       "devices",
				"filter_host":   "10.0.0.1",
				"filter_device": "srv",
				"sortby":        "device",
				"apitoken":      "prtg-secret",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPrtgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != "/api/table.json" {
					t.Errorf("%s %s, want GET /api/table.json", r.Method, r.URL.Path)
				}
				for key, want := range tc.want {
					if key == "filter_status" {
						if got := r.URL.Query()["filter_status"]; len(got) != 2 || got[0] != "1" || got[1] != "3" {
							t.Errorf("filter_status = %v", got)
						}
						continue
					}
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				if r.URL.Query().Get("columns") == "" {
					t.Error("missing columns")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"sensors":[],"devices":[],"treesize":2,"prtg-version":"24.1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: prtgTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || result["raw"] == nil || result["treeSize"] != 2 {
				t.Fatalf("output = %v", out)
			}
			if !called {
				t.Fatal("upstream not called")
			}
		})
	}
}

func TestPrtgClassicValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPrtgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"prtg-secret rejected","errorcode":401}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"prtg_classic.list_sensors", map[string]any{"sortDescending": true}},
		{"prtg_classic.list_sensors", map[string]any{"sortBy": "unknown"}},
		{"prtg_classic.list_sensors", map[string]any{"filterStatus": []any{99}}},
		{"prtg_classic.list_devices", map[string]any{"count": 999999}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: prtgTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prtg_classic.list_devices", Credentials: `{"apiKey":"prtg-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prtg_classic.list_devices", Credentials: prtgTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "prtg-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prtg_classic.unknown", Credentials: prtgTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPrtgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prtg_classic.list_devices", Credentials: prtgTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
