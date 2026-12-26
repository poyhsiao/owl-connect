package providers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/providers"
	"app/services/providers/providertest"
)

func TestActionSpecBuildsPathQueryAndBody(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotBody, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	spec := providers.ActionSpec{
		Method: http.MethodPost,
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber:int}",
		Query: []providers.ActionField{
			{Name: "state", Input: "state", Kind: providers.ActionString},
			{Name: "page", Input: "page", Kind: providers.ActionPositiveInt},
			{Name: "labels", Input: "labels", Kind: providers.ActionCSV},
		},
		Body: []providers.ActionField{
			{Name: "title", Input: "title", Kind: providers.ActionString, Required: true},
			{Name: "closed", Input: "closed", Kind: providers.ActionBool},
			{Name: "assignees", Input: "assignees", Kind: providers.ActionStringSlice},
			{Name: "constant", Kind: providers.ActionConst, Const: "v1"},
		},
	}
	input := map[string]any{
		"owner":       "org/name",
		"repo":        "my repo",
		"issueNumber": float64(7),
		"state":       "open",
		"page":        float64(2),
		"labels":      []any{"bug", "urgent"},
		"title":       "Fix it",
		"closed":      false,
		"assignees":   []any{"alice"},
	}

	out, err := providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL, spec, input,
		map[string]string{"Authorization": "token secret"}, "secret")
	if err != nil {
		t.Fatalf("ExecuteActionSpec: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/repos/org%2Fname/my%20repo/issues/7" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotQuery != "labels=bug%2Curgent&page=2&state=open" {
		t.Fatalf("query = %s", gotQuery)
	}
	if gotAuth != "token secret" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody != `{"assignees":["alice"],"closed":false,"constant":"v1","title":"Fix it"}` {
		t.Fatalf("body = %s", gotBody)
	}
	if out.(map[string]any)["ok"] != true {
		t.Fatalf("out = %#v", out)
	}
	pathOut, err := providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL,
		providers.ActionSpec{Method: http.MethodGet, Path: "/files/{filePath:path}"},
		map[string]any{"filePath": "dir a/my file.txt"}, nil, "")
	if err != nil || pathOut == nil || gotPath != "/files/dir%20a/my%20file.txt" {
		t.Fatalf("path placeholder: path=%q err=%v", gotPath, err)
	}
}

func TestActionSpecValidationAndRedaction(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key secret"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	spec := providers.ActionSpec{
		Method: http.MethodGet,
		Path:   "/items/{id:int}",
		Body: []providers.ActionField{
			{Name: "mode", Input: "mode", Kind: providers.ActionString, Enum: []string{"fast", "slow"}},
		},
	}

	for _, input := range []map[string]any{
		{"id": "abc"},
		{"id": float64(0)},
		{"id": float64(1), "mode": "unknown"},
	} {
		_, err := providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL, spec, input, nil, "secret")
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL,
		providers.ActionSpec{Method: http.MethodGet, Path: "/fail"}, nil, nil, "secret")
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("message = %q", err.Error())
	}

	_, err = providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL, spec,
		map[string]any{"id": float64(1)}, nil, "")
	if err != nil {
		t.Fatalf("valid request: %v", err)
	}
}

func TestActionSpecRawBody(t *testing.T) {
	t.Parallel()

	var gotBody, gotContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotBody, gotContentType = string(raw), r.Header.Get("Content-Type")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	_, err := providers.ExecuteActionSpec(context.Background(), server.Client(), server.URL,
		providers.ActionSpec{Method: http.MethodPost, Path: "/rows/delete", RawBody: `[1,2]`}, nil, nil, "")
	if err != nil {
		t.Fatalf("ExecuteActionSpec: %v", err)
	}
	if gotBody != `[1,2]` || gotContentType != "application/json" {
		t.Fatalf("body=%s content-type=%q", gotBody, gotContentType)
	}
}

func TestResolveProviderBaseURL(t *testing.T) {
	t.Parallel()

	if _, err := providers.ResolveProviderBaseURL("http://127.0.0.1:8080", "Gotify", false); err == nil {
		t.Fatal("expected private http baseUrl to be rejected by default")
	}
	if _, err := providers.ResolveProviderBaseURL("https://example.com/base?x=1#frag", "Gotify", false); err != nil {
		t.Fatalf("public baseUrl: %v", err)
	}
	url, err := providers.ResolveProviderBaseURL("https://example.com/base/", "Gotify", false)
	if err != nil || url != "https://example.com/base" {
		t.Fatalf("baseUrl = %q, %v", url, err)
	}
	url, err = providers.ResolveProviderBaseURL("http://127.0.0.1:8080", "Gotify", true)
	if err != nil || url != "http://127.0.0.1:8080" {
		t.Fatalf("opt-in baseUrl = %q, %v", url, err)
	}
	if _, err := providers.ResolveProviderBaseURL("https://user:pass@example.com", "Gotify", true); err == nil {
		t.Fatal("expected userinfo in baseUrl to be rejected")
	}
}
