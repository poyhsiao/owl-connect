package devtools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestUpstashRedisNormalizesRestURL(t *testing.T) {
	t.Parallel()
	executor := NewUpstashRedisExecutor()
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "root", value: "https://my-db.upstash.io"},
		{name: "trailing slash", value: "https://my-db.upstash.io/"},
		{name: "http", value: "http://my-db.upstash.io", wantErr: true},
		{name: "port", value: "https://my-db.upstash.io:6379", wantErr: true},
		{name: "path", value: "https://my-db.upstash.io/foo", wantErr: true},
		{name: "query", value: "https://my-db.upstash.io?x=1", wantErr: true},
		{name: "foreign host", value: "https://example.com", wantErr: true},
		{name: "suffix trick", value: "https://upstash.io.evil.com", wantErr: true},
		{name: "credentials", value: "https://user:pass@my-db.upstash.io", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executor.normalizeRestURL(tt.value)
			if tt.wantErr {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
				return
			}
			if err != nil {
				t.Fatalf("normalizeRestURL() = %v", err)
			}
			if got.String() != "https://my-db.upstash.io" {
				t.Fatalf("normalized = %q", got)
			}
		})
	}
}

func TestUpstashRedisCommandMapsResponses(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	payload := `{"result":"value"}`
	var body, authorization string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		authorization = r.Header.Get("authorization")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	}))
	executor := &upstashRedisExecutor{client: server.Client()}
	restURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	result, err := executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	if err != nil || result != "value" {
		t.Fatalf("command() = %v, %v", result, err)
	}
	if body != `["GET","key"]` || authorization != "Bearer token" {
		t.Fatalf("body = %q, authorization = %q", body, authorization)
	}

	status = http.StatusBadRequest
	payload = `{"error":"ERR wrong type"}`
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "ERR wrong type") {
		t.Fatalf("err = %v", err)
	}

	payload = `{"error":"max daily request limit exceeded"}`
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnauthorized
	payload = `{"error":"bad token"}`
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, true)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusOK
	payload = `{"error":"boom"}`
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	payload = `{}`
	_, err = executor.command(ctx, restURL, "token", []any{"GET", "key"}, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestUpstashRedisExecuteValidatesBeforeCalling(t *testing.T) {
	t.Parallel()
	executor := NewUpstashRedisExecutor()
	credentials := `{"restUrl":"https://my-db.upstash.io","restToken":"token"}`
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "upstash_redis.set",
		Input:       map[string]any{"key": "k", "value": "v", "condition": "BAD"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "upstash_redis.get",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "upstash_redis.get",
		Input:       map[string]any{"key": "k"},
		Credentials: `{"restUrl":"https://example.com","restToken":"token"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestUpstashRedisScanResult(t *testing.T) {
	t.Parallel()
	cursor, keys, err := upstashRedisScanResult([]any{"12", []any{"a", "b"}})
	if err != nil || cursor != "12" || len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("scan = %q, %v, %v", cursor, keys, err)
	}
	cursor, _, err = upstashRedisScanResult([]any{float64(0), []any{}})
	if err != nil || cursor != "0" {
		t.Fatalf("numeric cursor = %q, %v", cursor, err)
	}
	for _, bad := range []any{
		"nope",
		[]any{"1"},
		[]any{"1", "not-a-list"},
		[]any{"1", []any{float64(2)}},
	} {
		if _, _, err := upstashRedisScanResult(bad); err == nil {
			t.Fatalf("scan result %#v: want error", bad)
		}
	}
}
