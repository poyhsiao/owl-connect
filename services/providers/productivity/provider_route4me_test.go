package productivity

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func route4meTestExecutor(t *testing.T, handler http.HandlerFunc) *route4meExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRoute4meExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestRoute4meExecutorCreateAndList(t *testing.T) {
	t.Parallel()
	var lastMethod, lastBody string
	executor := route4meTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastMethod, lastBody = r.Method, string(body)
		if r.URL.Query().Get("api_key") != "secret" {
			t.Errorf("api_key = %q", r.URL.Query().Get("api_key"))
		}
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"optimization_problem_id":"opt-1","state":1,"routes":[{"route_id":"r-1"}],"addresses":[{},{}]}]`)
			return
		}
		_, _ = io.WriteString(w, `{"optimization_problem_id":"opt-1","state":1,"routes":[{"route_id":"r-1"}],"addresses":[{}]}`)
	})

	created, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "route4me.create_optimization",
		Input:       map[string]any{"parameters": map[string]any{"algorithm_type": "TSP"}, "addresses": []any{map[string]any{"address": "A"}}},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody != `{"addresses":[{"address":"A"}],"parameters":{"algorithm_type":"TSP"}}` {
		t.Fatalf("create request = %s %s", lastMethod, lastBody)
	}
	if created.(map[string]any)["optimizationProblemId"] != "opt-1" {
		t.Fatalf("created = %#v", created)
	}

	listed, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "route4me.list_optimizations",
		Input:       map[string]any{"state": float64(1), "limit": float64(10)},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	optimization := listed.(map[string]any)["optimizations"].([]any)[0].(map[string]any)
	if optimization["routeCount"] != 1 || optimization["addressCount"] != 2 {
		t.Fatalf("optimization = %#v", optimization)
	}
}

func TestRoute4meExecutorDelete(t *testing.T) {
	t.Parallel()
	var lastMethod, lastBody string
	executor := route4meTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastMethod, lastBody = r.Method, string(body)
		_, _ = io.WriteString(w, `{"status":true,"removed":2}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "route4me.delete_optimizations",
		Input:       map[string]any{"optimizationProblemIds": []any{"opt-1", "opt-2"}},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastMethod != http.MethodDelete || lastBody != `{"optimization_problem_ids":["opt-1","opt-2"]}` {
		t.Fatalf("request = %s %s", lastMethod, lastBody)
	}
	if out.(map[string]any)["removed"] != 2 {
		t.Fatalf("output = %#v", out)
	}
}

func TestRoute4meExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := route4meTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"route4me.create_optimization", map[string]any{"addresses": []any{map[string]any{"address": "A"}}}},
		{"route4me.create_optimization", map[string]any{"parameters": map[string]any{}}},
		{"route4me.delete_optimizations", map[string]any{}},
		{"route4me.delete_optimizations", map[string]any{"optimizationProblemIds": []any{}}},
		{"route4me.list_optimizations", map[string]any{"state": float64(-1)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "route4me.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestRoute4meExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `plain failure`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := route4meTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "route4me.list_optimizations",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestRoute4meExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := route4meTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "route4me.list_optimizations",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
