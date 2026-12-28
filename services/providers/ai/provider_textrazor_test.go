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

const textrazorTestCredentials = `{"apiKey":"textrazor-secret"}`

func newTextrazorTestExecutor(t *testing.T, handler http.HandlerFunc) *textrazorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTextrazorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTextrazorActions(t *testing.T) {
	t.Parallel()

	executor := newTextrazorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-TextRazor-Key"); got != "textrazor-secret" {
			t.Errorf("X-TextRazor-Key = %q", got)
		}
		switch {
		case r.URL.Path == "/account/" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"plan":"free","requestsUsedToday":3}`))
		case r.URL.Path == "/" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			form := string(body)
			switch {
			case strings.Contains(form, "extractors=categories"):
				if !strings.Contains(form, "classifiers=cat1") {
					t.Errorf("classify form = %q", form)
				}
			case strings.Contains(form, "entities.allowOverlap=true"):
				if !strings.Contains(form, "extractors=entities") {
					t.Errorf("entities form = %q", form)
				}
			default:
				if !strings.Contains(form, "text=hello") || !strings.Contains(form, "extractors=entities%2Ctopics") {
					t.Errorf("analyze form = %q", form)
				}
			}
			_, _ = w.Write([]byte(`{"ok":true,"response":{"entities":[]}}`))
		case r.URL.Path == "/categories/c1" && r.Method == http.MethodPut:
			csvBody, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(csvBody), "cat-a") {
				t.Errorf("csv body = %q", csvBody)
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.URL.Path == "/categories/c1/_all" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"categories":[]}`))
		case r.URL.Path == "/entities/d1" && r.Method == http.MethodPut:
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.URL.Path == "/entities/d1/_all" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"text":"Acme"`) {
				t.Errorf("entries body = %q", body)
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			t.Errorf("unexpected request = %s %s", r.Method, r.URL.Path)
			_, _ = w.Write([]byte(`{}`))
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{action: "textrazor.account_info", want: "plan"},
		{action: "textrazor.analyze_content", input: map[string]any{"text": "hello", "extractors": []any{"entities", "topics"}}, want: "response"},
		{action: "textrazor.extract_entities", input: map[string]any{"text": "hello", "entities_allow_overlap": true}, want: "response"},
		{action: "textrazor.classify_text", input: map[string]any{"text": "hello", "classifiers": []any{"cat1"}}, want: "response"},
		{action: "textrazor.custom_classifier_manager", input: map[string]any{"operation": "create_update", "classifier_id": "c1", "categories": []any{map[string]any{"category_id": "cat-a", "query": "acme"}}}, want: "categoryCount"},
		{action: "textrazor.custom_classifier_manager", input: map[string]any{"operation": "get_categories", "classifier_id": "c1"}, want: "categories"},
		{action: "textrazor.dictionary_manager", input: map[string]any{"operation": "create", "dictionary_id": "d1"}, want: "success"},
		{action: "textrazor.dictionary_manager", input: map[string]any{"operation": "add_entries", "dictionary_id": "d1", "entries": []any{map[string]any{"text": "Acme"}}}, want: "entryCount"},
	}
	for _, tc := range cases {
		t.Run(tc.action+"_"+tc.want, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: textrazorTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.want]; !ok {
				t.Fatalf("output missing %q: %v", tc.want, out)
			}
		})
	}
}

func TestTextrazorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTextrazorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"textrazor-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textrazor.account_info", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textrazor.analyze_content", Credentials: textrazorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textrazor.custom_classifier_manager", Credentials: textrazorTestCredentials, Input: map[string]any{"operation": "bogus", "classifier_id": "c1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textrazor.account_info", Credentials: textrazorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "textrazor-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textrazor.unknown", Credentials: textrazorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
