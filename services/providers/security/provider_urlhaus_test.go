package security

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const urlhausTestCredentials = `{"apiKey":"test-key"}`

func newUrlhausTestExecutor(t *testing.T, handler http.HandlerFunc) *urlhausExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUrlhausExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestUrlhausLookupURL(t *testing.T) {
	t.Parallel()

	var gotKey, gotContentType string
	var gotForm url.Values
	executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotContentType = r.Header.Get("Auth-Key"), r.Header.Get("content-type")
		if r.Method != http.MethodPost || r.URL.Path != "/v1/url/" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		_, _ = io.WriteString(w, `{"query_status":"ok","id":9,"url":"https://example.com/x","threat":"malware_download",
			"blacklists":{"surbl":"listed"},"takedown_time_seconds":30,"tags":["a"],"last_online":"2026-01-01",
			"payloads":[{"firstseen":"2026-01-01","response_size":123,"signature":"Emotet"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "urlhaus.lookup_url",
		Input:       map[string]any{"url": " https://example.com/x "},
		Credentials: urlhausTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_url: %v", err)
	}
	if gotKey != "test-key" || gotContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("headers = key %q, content-type %q", gotKey, gotContentType)
	}
	if gotForm.Get("url") != "https://example.com/x" {
		t.Fatalf("form = %#v", gotForm)
	}
	payload := out.(map[string]any)
	if payload["found"] != true || payload["query_status"] != "ok" {
		t.Fatalf("payload = %#v", payload)
	}
	entry := payload["entry"].(map[string]any)
	if entry["id"] != "9" || entry["takedown_time_seconds"] != 30 || entry["last_online"] != "2026-01-01" {
		t.Fatalf("entry = %#v", entry)
	}
	blacklists := entry["blacklists"].(map[string]any)
	if blacklists["surbl"] != "listed" || blacklists["spamhaus_dbl"] != "" {
		t.Fatalf("blacklists = %#v", blacklists)
	}
	payloads := entry["payloads"].([]any)
	first := payloads[0].(map[string]any)
	if first["response_size"] != "123" || first["signature"] != "Emotet" || first["filename"] != nil {
		t.Fatalf("payload = %#v", first)
	}
}

func TestUrlhausNotFoundAndInvalid(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status string
		code   string
	}{
		{"no results", `no_results`, ""},
		{"invalid url", `invalid_url`, "invalid_input"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"query_status":"`+test.status+`"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "urlhaus.lookup_url", Input: map[string]any{"url": "https://example.com/x"}, Credentials: urlhausTestCredentials,
			})
			if test.code != "" {
				providertest.RequireRuntimeStatus(t, err, test.code, http.StatusUnprocessableEntity)

				return
			}
			if err != nil {
				t.Fatalf("lookup_url: %v", err)
			}
			payload := out.(map[string]any)
			if payload["found"] != false {
				t.Fatalf("payload = %#v", payload)
			}
			if _, ok := payload["entry"]; ok {
				t.Fatalf("entry should be omitted: %#v", payload)
			}
		})
	}
}

func TestUrlhausInputValidation(t *testing.T) {
	t.Parallel()

	executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, target := range []any{"", "not a url", "ftp://example.com/x", "/relative", float64(1)} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "urlhaus.lookup_url", Input: map[string]any{"url": target}, Credentials: urlhausTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestUrlhausMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"empty body", ``},
		{"missing status", `{}`},
		{"unexpected status", `{"query_status":"error"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "urlhaus.lookup_url", Input: map[string]any{"url": "https://example.com/x"}, Credentials: urlhausTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestUrlhausUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `rate limited`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `invalid auth key`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, ``, "provider_error", 400},
		{"server error", http.StatusInternalServerError, `boom`, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "urlhaus.lookup_url", Input: map[string]any{"url": "https://example.com/x"}, Credentials: urlhausTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestUrlhausCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newUrlhausTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "urlhaus.lookup_url", Input: map[string]any{"url": "https://example.com/x"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestUrlhausUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewUrlhausExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlhaus.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
