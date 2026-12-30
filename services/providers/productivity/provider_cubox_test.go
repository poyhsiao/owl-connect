package productivity

import (
	"app/services/providers/providertest"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
)

func TestCuboxNormalizesAPIURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "save url", value: "https://cubox.pro/c/api/save/abcdef"},
		{name: "trailing slash", value: "https://cubox.pro/c/api/save/abcdef/"},
		{name: "http", value: "http://cubox.pro/c/api/save/abcdef", wantErr: true},
		{name: "other host", value: "https://example.com/c/api/save/abcdef", wantErr: true},
		{name: "port", value: "https://cubox.pro:8443/c/api/save/abcdef", wantErr: true},
		{name: "wrong path", value: "https://cubox.pro/c/api/other/abcdef", wantErr: true},
		{name: "query", value: "https://cubox.pro/c/api/save/abcdef?x=1", wantErr: true},
		{name: "credentials", value: "https://user:pass@cubox.pro/c/api/save/abcdef", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := normalizeCuboxAPIURL(tt.value)
			if tt.wantErr {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
				return
			}
			if err != nil {
				t.Fatalf("normalizeCuboxAPIURL() = %v", err)
			}
		})
	}
}

func TestCuboxSave(t *testing.T) {
	t.Parallel()
	code := float64(200)
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"code":`+strconv.FormatFloat(code, 'f', -1, 64)+`}`)
	})
	executor := &cuboxExecutor{client: server.Client()}

	out, err := executor.save(context.Background(), server.URL, map[string]any{
		"type": "url", "content": "https://example.com/article", "tags": []any{"go"},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if out.(map[string]any)["queued"] != true {
		t.Fatalf("out = %#v", out)
	}
	if body["content"] != "https://example.com/article" || len(body["tags"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}

	code = 500
	_, err = executor.save(context.Background(), server.URL, map[string]any{"type": "url", "content": "https://example.com"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCuboxBlocksPrivateTargets(t *testing.T) {
	t.Parallel()
	blocking := &cuboxExecutor{}
	_, err := blocking.publicURL(context.Background(), "http://127.0.0.1:8080/admin")
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	allowed := &cuboxExecutor{}
	if _, err := allowed.publicURL(allowPrivateTestContext(context.Background()), "http://127.0.0.1:8080/admin"); err != nil {
		t.Fatalf("allowed: %v", err)
	}

	_, err = blocking.publicURL(context.Background(), "ftp://example.com")
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
