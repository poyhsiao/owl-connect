package security

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newVirustotalTestExecutor(t *testing.T, handler http.HandlerFunc) *virustotalExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVirustotalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func virustotalExecute(executor *virustotalExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestVirustotalActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotMethod, gotKey, gotQuery, gotBody string
	executor := newVirustotalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotKey, gotQuery = r.URL.Path, r.Method, r.Header.Get("x-apikey"), r.URL.RawQuery
		body := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(body)
		}
		gotBody = string(body)
		_, _ = w.Write([]byte(`{"data":{"id":"ok"}}`))
	})

	const creds = `{"apiKey":"vt-secret"}`
	out, err := virustotalExecute(executor, "virustotal.get_domain_report", map[string]any{"domain": "example.com"}, creds)
	if err != nil {
		t.Fatalf("get_domain_report: %v", err)
	}
	if gotPath != "/domains/example.com" || gotKey != "vt-secret" || gotMethod != http.MethodGet {
		t.Fatalf("request = %s %s %s", gotMethod, gotPath, gotKey)
	}
	if out.(map[string]any)["data"].(map[string]any)["id"] != "ok" {
		t.Fatalf("out = %#v", out)
	}

	out, err = virustotalExecute(executor, "virustotal.search", map[string]any{"query": "example.com", "limit": float64(5)}, creds)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !strings.Contains(gotQuery, "query=example.com") || !strings.Contains(gotQuery, "limit=5") {
		t.Fatalf("query = %s", gotQuery)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"virustotal.get_url_report", map[string]any{"url": "https://example.com"}, "/urls/" + base64.RawURLEncoding.EncodeToString([]byte("https://example.com"))},
		{"virustotal.get_domain_relationships", map[string]any{"domain": "example.com", "relationship": "subdomains"}, "/domains/example.com/subdomains"},
		{"virustotal.get_ip_address_relationships", map[string]any{"ipAddress": "1.2.3.4", "relationship": "domains", "descriptorsOnly": true}, "/ip_addresses/1.2.3.4/relationships/domains"},
		{"virustotal.get_comments", map[string]any{"fileId": "abc"}, "/files/abc/comments"},
		{"virustotal.get_votes", map[string]any{"domain": "example.com"}, "/domains/example.com/votes"},
	} {
		if _, err := virustotalExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotPath != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, gotPath, tc.wantPath)
		}
	}

	if _, err := virustotalExecute(executor, "virustotal.add_vote", map[string]any{"domain": "example.com", "verdict": "malicious"}, creds); err != nil {
		t.Fatalf("add_vote: %v", err)
	}
	if gotPath != "/domains/example.com/votes" || !strings.Contains(gotBody, `"verdict":"malicious"`) {
		t.Fatalf("request = %s %s", gotPath, gotBody)
	}

	if _, err := virustotalExecute(executor, "virustotal.scan_url", map[string]any{"url": "https://example.com"}, creds); err != nil {
		t.Fatalf("scan_url: %v", err)
	}
	if gotPath != "/urls" || !strings.Contains(gotBody, "url=https") {
		t.Fatalf("request = %s %s", gotPath, gotBody)
	}

	if _, err := virustotalExecute(executor, "virustotal.upload_file", map[string]any{"contentBase64": base64.StdEncoding.EncodeToString([]byte("sample"))}, creds); err != nil {
		t.Fatalf("upload_file: %v", err)
	}
	if gotPath != "/files" || !strings.Contains(gotBody, "sample") {
		t.Fatalf("request = %s %s", gotPath, gotBody)
	}
}

func TestVirustotalValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVirustotalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid vt-secret"}}`))
	})

	const creds = `{"apiKey":"vt-secret"}`
	_, err := virustotalExecute(executor, "virustotal.get_comments", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = virustotalExecute(executor, "virustotal.get_url_report", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = virustotalExecute(executor, "virustotal.get_domain_report", nil, `{}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = virustotalExecute(executor, "virustotal.get_domain_report", map[string]any{"domain": "example.com"}, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vt-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
