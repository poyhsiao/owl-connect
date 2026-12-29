package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const predisAITestCredentials = `{"apiKey":"predis-secret"}`

func newPredisAITestExecutor(t *testing.T, handler http.HandlerFunc) *predisAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPredisAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPredisAIActions(t *testing.T) {
	t.Parallel()

	t.Run("list_templates", func(t *testing.T) {
		t.Parallel()
		var path, query, auth string
		executor := newPredisAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			path, query, auth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
			_, _ = io.WriteString(w, `{"templates":[{"template_id":"t1"}],"total_pages":2}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "predis_ai.list_templates",
			Input:       map[string]any{"brandId": "b1", "postType": "single", "pageNumber": float64(1)},
			Credentials: predisAITestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if path != "/get_templates/" || !strings.Contains(query, "brand_id=b1") || !strings.Contains(query, "post_type=single") || auth != "predis-secret" {
			t.Fatalf("%s?%s auth=%q", path, query, auth)
		}
		if out.(map[string]any)["totalPages"].(int) != 2 {
			t.Fatalf("out = %#v", out)
		}
	})

	t.Run("list_posts", func(t *testing.T) {
		t.Parallel()
		var path, query string
		executor := newPredisAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			path, query = r.URL.Path, r.URL.RawQuery
			_, _ = io.WriteString(w, `{"posts":[{"post_id":"p1"}]}`)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "predis_ai.list_posts",
			Input:       map[string]any{"brandId": "b1", "itemsPerPage": float64(5)},
			Credentials: predisAITestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if path != "/get_posts/" || !strings.Contains(query, "items_n=5") {
			t.Fatalf("%s?%s", path, query)
		}
	})

	t.Run("create_content", func(t *testing.T) {
		t.Parallel()
		var path, method string
		var body string
		executor := newPredisAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			path, method = r.URL.Path, r.Method
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
			_, _ = io.WriteString(w, `{"post_ids":["p1"],"post_status":"queued"}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "predis_ai.create_content",
			Input: map[string]any{
				"brandId": "b1", "text": "Write a short post about coffee", "mediaType": "image",
				"templateIds": []any{"t1"},
			},
			Credentials: predisAITestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if path != "/create_content/" || method != http.MethodPost || !strings.Contains(body, `name="brand_id"`) || !strings.Contains(body, "b1") {
			t.Fatalf("%s %s body=%q", method, path, body)
		}
		if out.(map[string]any)["postStatus"] != "queued" {
			t.Fatalf("out = %#v", out)
		}
	})
}

func TestPredisAIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPredisAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"predis-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"predis_ai.list_posts", map[string]any{}},
		{"predis_ai.list_templates", map[string]any{}},
		{"predis_ai.create_content", map[string]any{"brandId": "b1", "text": "too short"}},
		{"predis_ai.create_content", map[string]any{"brandId": "b1", "text": "three words here"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: predisAITestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predis_ai.unknown", Credentials: predisAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "predis_ai.list_posts", Input: map[string]any{"brandId": "b1"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predis_ai.list_posts", Input: map[string]any{"brandId": "b1"}, Credentials: predisAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "predis-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPredisAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predis_ai.list_posts", Input: map[string]any{"brandId": "b1"}, Credentials: predisAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
