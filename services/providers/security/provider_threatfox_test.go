package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const threatfoxTestCredentials = `{"apiKey":"test-key"}`

func newThreatfoxTestExecutor(t *testing.T, handler http.HandlerFunc) *threatfoxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewThreatfoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestThreatfoxLookupIOC(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Auth-Key")
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"query_status":"ok","data":[
			{"id":42,"ioc":"1.2.3.4:80","threat_type":"botnet_cc","confidence_level":90,
			 "last_seen":"2026-01-01","reference":"https://example.com","tags":["c2"],
			 "malware_samples":[{"time_stamp":"2026-01-01","md5_hash":"abc"}]}
		]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "threatfox.lookup_ioc",
		Input:       map[string]any{"ioc": " 1.2.3.4:80 "},
		Credentials: threatfoxTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_ioc: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("Auth-Key = %q", gotKey)
	}
	if gotBody["query"] != "search_ioc" || gotBody["search_term"] != "1.2.3.4:80" || gotBody["exact_match"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["found"] != true || payload["query_status"] != "ok" {
		t.Fatalf("payload = %#v", payload)
	}
	entry := payload["entries"].([]any)[0].(map[string]any)
	if entry["id"] != "42" || entry["confidence_level"] != 90 || entry["last_seen"] != "2026-01-01" {
		t.Fatalf("entry = %#v", entry)
	}
	if tags := entry["tags"].([]any); len(tags) != 1 || tags[0] != "c2" {
		t.Fatalf("tags = %#v", entry["tags"])
	}
	sample := entry["malware_samples"].([]any)[0].(map[string]any)
	if sample["md5_hash"] != "abc" || sample["sha256_hash"] != "" {
		t.Fatalf("sample = %#v", sample)
	}
}

func TestThreatfoxHashLookupAndNotFound(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"query_status":"no_result"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "threatfox.lookup_ioc",
		Input:       map[string]any{"ioc": "44d88612fea8a8f36de82e1278abb02f"},
		Credentials: threatfoxTestCredentials,
	})
	if err != nil {
		t.Fatalf("lookup_ioc: %v", err)
	}
	if gotBody["query"] != "search_hash" || gotBody["hash"] != "44d88612fea8a8f36de82e1278abb02f" {
		t.Fatalf("body = %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["found"] != false || payload["query_status"] != "no_result" {
		t.Fatalf("payload = %#v", payload)
	}
	if _, ok := payload["entries"]; ok {
		t.Fatalf("entries should be omitted: %#v", payload)
	}
}

func TestThreatfoxInputValidation(t *testing.T) {
	t.Parallel()

	executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, ioc := range []any{nil, "", "  ", "1.2.3.4 5", float64(1)} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "threatfox.lookup_ioc", Input: map[string]any{"ioc": ioc}, Credentials: threatfoxTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestThreatfoxMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"empty body", ``},
		{"missing status", `{"data":[]}`},
		{"unexpected status", `{"query_status":"error"}`},
		{"ok without data", `{"query_status":"ok"}`},
		{"data item not object", `{"query_status":"ok","data":[1]}`},
		{"sample not object", `{"query_status":"ok","data":[{"malware_samples":[1]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "threatfox.lookup_ioc", Input: map[string]any{"ioc": "x"}, Credentials: threatfoxTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestThreatfoxUpstreamErrors(t *testing.T) {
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
			executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "threatfox.lookup_ioc", Input: map[string]any{"ioc": "x"}, Credentials: threatfoxTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestThreatfoxCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newThreatfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "threatfox.lookup_ioc", Input: map[string]any{"ioc": "x"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestThreatfoxUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewThreatfoxExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "threatfox.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
