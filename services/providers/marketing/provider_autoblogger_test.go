package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const autobloggerTestCredentials = `{"apiKey":"secret","dashboardEmail":"you@example.com"}`

func newAutobloggerTestExecutor(t *testing.T, handler http.HandlerFunc) *autobloggerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &autobloggerExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAutobloggerCreateArticle(t *testing.T) {
	t.Parallel()

	executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/articles" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if body["api_key"] != "secret" || body["dashboard_email"] != "you@example.com" || body["request_type"] != "create_article" {
			t.Fatalf("body = %#v", body)
		}
		if body["title"] != "My title" {
			t.Fatalf("title = %#v", body["title"])
		}
		for field, want := range map[string]any{
			"language": "English", "length": "medium", "tone_of_voice": "third-person",
			"writing_style": "professional", "type_of_article": "informative", "faqs": "yes",
			"imagegeneration": "no", "godlikemode": "no", "serp_location": "us",
			"outlinefromcompetition": "yes", "keytakeaways": "yes", "externallinks": "yes",
			"videoembed": "no", "source_context": "na", "wordpresspush": "no", "wp_status": "draft",
			"wp_customtext": "na", "applyautogenerateslugs": "no", "applyautogeneratetitles": "no",
			"combotpush": "no", "combot_triggerid": "na", "intense_optimize": "no",
			"ai_proofreader": "no", "proofreading_guidelines": "na", "infographics": "no",
		} {
			if body[field] != want {
				t.Errorf("%s = %#v, want %#v", field, body[field], want)
			}
		}
		_, _ = io.WriteString(w, `{"status":"success","article_id":"a1","credits_used":2,"credits_remaining":8}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autoblogger.create_article",
		Credentials: autobloggerTestCredentials,
		Input:       map[string]any{"title": "My title"},
	})
	if err != nil {
		t.Fatalf("create_article: %v", err)
	}
	result := out.(map[string]any)
	if result["article_id"] != "a1" || result["credits_used"] != float64(2) || result["credits_remaining"] != float64(8) {
		t.Fatalf("result = %#v", result)
	}
}

func TestAutobloggerFetchArticle(t *testing.T) {
	t.Parallel()

	executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if body["request_type"] != "fetch_article" || body["url_token"] != "a1" {
			t.Fatalf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"status":"completed","final_title":"T","final_article":"Body","message":"done"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autoblogger.fetch_article",
		Credentials: autobloggerTestCredentials,
		Input:       map[string]any{"url_token": "a1"},
	})
	if err != nil {
		t.Fatalf("fetch_article: %v", err)
	}
	result := out.(map[string]any)
	if result["status"] != "completed" || result["final_article"] != "Body" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAutobloggerUnexpectedStatus(t *testing.T) {
	t.Parallel()

	executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"queued"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autoblogger.fetch_article",
		Credentials: autobloggerTestCredentials,
		Input:       map[string]any{"url_token": "a1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAutobloggerInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, tc := range []struct {
		name        string
		credentials string
		actionID    string
		input       map[string]any
	}{
		{"missing title", autobloggerTestCredentials, "autoblogger.create_article", map[string]any{}},
		{"missing url token", autobloggerTestCredentials, "autoblogger.fetch_article", map[string]any{}},
		{"missing dashboard email", `{"apiKey":"secret"}`, "autoblogger.fetch_article", map[string]any{"url_token": "a1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: tc.credentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAutobloggerUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"error":"invalid api key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusPaymentRequired, `{"error":"no credits"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusBadRequest, `{"error":"bad title"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "autoblogger.fetch_article",
				Credentials: autobloggerTestCredentials,
				Input:       map[string]any{"url_token": "a1"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAutobloggerCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAutobloggerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  ","dashboardEmail":"a@b.c"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "autoblogger.fetch_article",
			Credentials: credentials,
			Input:       map[string]any{"url_token": "a1"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
