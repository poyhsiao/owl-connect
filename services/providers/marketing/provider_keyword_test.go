package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKeywordExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "keyword-secret-456"
	var paths []string
	status := http.StatusOK
	body := `{"data":{"type":"users","id":"u1","attributes":{"email":"a@b.c"}}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeywordExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.get_current_user", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if record := out.(map[string]any); record["user"].(map[string]any)["id"] != "u1" {
		t.Fatalf("out = %#v", out)
	}
	if paths[0] != "GET /api/v2/users/self Bearer "+key {
		t.Fatalf("first path = %q", paths[0])
	}

	body = `{"data":[{"type":"groups","id":"g1","attributes":{"name":"SEO"}}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.list_projects", Credentials: credentials})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	if record := out.(map[string]any); len(record["projects"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	body = `{"data":{"type":"groups","id":"g1","attributes":{}}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyword.get_project",
		Credentials: credentials,
		Input:       map[string]any{"projectName": "my project"},
	}); err != nil {
		t.Fatalf("get_project: %v", err)
	}
	if paths[2] != "GET /api/v2/groups/my%20project Bearer "+key {
		t.Fatalf("get_project path = %q", paths[2])
	}

	body = `{"data":[{"type":"keywords","id":"k1","attributes":{}}],"meta":{"total":1},"links":{"next":null}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyword.list_keywords",
		Credentials: credentials,
		Input:       map[string]any{"projectName": "seo", "page": float64(2), "perPage": float64(10), "date": "2026-01-01"},
	}); err != nil {
		t.Fatalf("list_keywords: %v", err)
	}
	if !strings.Contains(paths[3], "/api/v2/groups/seo/keywords?") || !strings.Contains(paths[3], "per_page=10") {
		t.Fatalf("list_keywords path = %q", paths[3])
	}

	body = `{"data":{"type":"keywords","id":"k1","attributes":{}}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyword.get_keyword",
		Credentials: credentials,
		Input:       map[string]any{"projectName": "seo", "keywordId": "k1"},
	}); err != nil {
		t.Fatalf("get_keyword: %v", err)
	}

	body = `{"data":[{"region":"US","lang":"en","type":"google","total":10}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyword.list_project_regions",
		Credentials: credentials,
		Input:       map[string]any{"projectName": "seo"},
	})
	if err != nil {
		t.Fatalf("list_project_regions: %v", err)
	}
	if record := out.(map[string]any); len(record["regions"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyword.list_keywords",
		Credentials: credentials,
		Input:       map[string]any{"projectName": "seo", "perPage": float64(999)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.list_projects", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.missing", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"errors":[{"message":"too many"}]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.list_projects", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.list_projects", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}

	status, body = http.StatusOK, `{}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyword.list_projects", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
