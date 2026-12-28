package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wisburgTestCredentials = `{"apiKey":"wisburg-secret"}`

func newWisburgTestExecutor(t *testing.T, handler http.HandlerFunc) *wisburgExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWisburgExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWisburgActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWisburgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		w.Header().Set("content-type", "application/json")
		switch {
		case gotPath == "/api/reports" || gotPath == "/api/company-reports" || gotPath == "/api/feed":
			_, _ = w.Write([]byte(`{"code":200,"request_id":"r1","data":{"items":[{"id":1}],"page_info":{"end_cursor":"c1"}}}`))
		case strings.HasPrefix(gotPath, "/api/reports/") || strings.HasPrefix(gotPath, "/api/articles/"):
			_, _ = w.Write([]byte(`{"code":200,"request_id":"r2","data":{"id":7,"title":"Macro"}}`))
		case strings.HasPrefix(gotPath, "/api/mikko-logs/"):
			_, _ = w.Write([]byte(`{"code":200,"request_id":"r3","data":{"id":8,"content":"note"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "wisburg.list_reports",
		Input:       map[string]any{"first": 10, "after": "c0", "query": "macro"},
		Credentials: wisburgTestCredentials,
	})
	if err != nil || gotAuth != "Bearer wisburg-secret" || !strings.Contains(gotQuery, "first=10") ||
		!strings.Contains(gotQuery, "query=macro") || out.(map[string]any)["requestId"] != "r1" ||
		len(out.(map[string]any)["items"].([]any)) != 1 ||
		out.(map[string]any)["pageInfo"].(map[string]any)["endCursor"] != "c1" {
		t.Fatalf("list_reports: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.get_report", Input: map[string]any{"id": 7},
		Credentials: wisburgTestCredentials,
	})
	if err != nil || gotPath != "/api/reports/7" || out.(map[string]any)["report"].(map[string]any)["title"] != "Macro" {
		t.Fatalf("get_report: out=%#v err=%v path=%s", out, err, gotPath)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.get_article", Input: map[string]any{"id": 7},
		Credentials: wisburgTestCredentials,
	})
	if err != nil || out.(map[string]any)["article"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("get_article: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.get_mikko_log", Input: map[string]any{"id": 8},
		Credentials: wisburgTestCredentials,
	})
	if err != nil || out.(map[string]any)["log"].(map[string]any)["content"] != "note" {
		t.Fatalf("get_mikko_log: out=%#v err=%v", out, err)
	}
}

func TestWisburgValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWisburgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"message":"bad wisburg-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.list_feed", Credentials: wisburgTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "wisburg-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.get_report", Input: map[string]any{"id": 0}, Credentials: wisburgTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	envelopeErr := newWisburgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":1001,"message":"invalid parameter"}`))
	})
	_, err = envelopeErr.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.list_feed", Credentials: wisburgTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wisburg.list_feed", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wisburg.unknown", Credentials: wisburgTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
