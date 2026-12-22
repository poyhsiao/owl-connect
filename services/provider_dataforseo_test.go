package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDataForSeoActions(t *testing.T) {
	t.Parallel()
	errorStatus := false
	invalidJSON := false
	var lastMethod, lastPath, lastAuth string
	var lastBody any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastAuth = r.Method, r.URL.Path, r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if invalidJSON {
			_, _ = io.WriteString(w, `not json`)
			return
		}
		if errorStatus {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"status_code":40100,"status_message":"auth failed"}`)
			return
		}
		switch r.URL.Path {
		case "/v3/appendix/user_data":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"login":"user@example.com","money":{"balance":10}}]}]}`)
		case "/v3/serp/google/organic/live/advanced":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"id":"t1","status_code":20000,"result":[{"keyword":"x"}],"cost":0.1}]}`)
		case "/v3/merchant/amazon/products/task_post":
			_, _ = io.WriteString(w, `{"status_code":20000,"cost":0.2,"tasks":[{"id":"t2","status_code":20100,"result":[],"path":["a","b"]}]}`)
		case "/v3/merchant/tasks_ready":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"se":"amazon","se_type":"products"},{"se":"google","se_type":"organic"}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &dataForSeoExecutor{client: server.Client(), apiURL: server.URL + "/v3"}
	credentials := `{"login":"login","password":"password"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("user data: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v3/appendix/user_data" || lastAuth != "Basic bG9naW46cGFzc3dvcmQ=" {
		t.Fatalf("request = %s %s auth=%q", lastMethod, lastPath, lastAuth)
	}
	if out.(map[string]any)["login"] != "user@example.com" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "dataforseo.google_organic_live_advanced",
		Input:       map[string]any{"keyword": "golang", "locationCode": float64(2840), "depth": float64(10)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("organic: %v", err)
	}
	if lastMethod != http.MethodPost {
		t.Fatalf("method = %s", lastMethod)
	}
	body := lastBody.([]any)[0].(map[string]any)
	if body["keyword"] != "golang" || body["location_code"] != float64(2840) || body["depth"] != float64(10) {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["task"].(map[string]any)["id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.google_organic_live_advanced", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.google_organic_live_advanced", Input: map[string]any{"keyword": "x", "depth": "deep"}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "dataforseo.submit_amazon_products_task",
		Input:       map[string]any{"keyword": "shoes"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("amazon products: %v", err)
	}
	task := out.(map[string]any)["task"].(map[string]any)
	if task["state"] != "running" || task["path"].([]any)[1] != "b" || out.(map[string]any)["cost"] != 0.2 {
		t.Fatalf("task = %#v out=%#v", task, out)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.list_amazon_tasks_ready", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("tasks ready: %v", err)
	}
	if results := out.(map[string]any)["results"].([]any); len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}

	errorStatus = true
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "provider_error")

	errorStatus = false
	invalidJSON = true
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "provider_error")
}

func TestDataForSeoIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"status_code":40100,"status_message":"auth failed"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"login":"user@example.com"}]}]}`)
	}))
	t.Cleanup(server.Close)
	executor := &dataForSeoExecutor{client: server.Client(), apiURL: server.URL + "/v3"}
	credentials := `{"login":"login","password":"password"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "user@example.com" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "connection_credential_invalid")
}
