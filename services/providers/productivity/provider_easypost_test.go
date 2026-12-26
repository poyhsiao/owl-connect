package productivity

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEasypostTestExecutor(t *testing.T, handler http.HandlerFunc) *easypostExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEasypostExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEasypostActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var listQuery string
	executor := newEasypostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		if r.URL.Path == "/trackers" && r.Method == http.MethodGet {
			listQuery = r.URL.RawQuery
		}
		switch {
		case r.URL.Path == "/addresses" || strings.HasPrefix(r.URL.Path, "/addresses/"):
			_, _ = io.WriteString(w, `{"address":{"id":"adr_1"}}`)
		case r.URL.Path == "/trackers" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"trackers":[{"id":"trk_1"}],"has_more":true}`)
		case strings.HasPrefix(r.URL.Path, "/trackers"):
			_, _ = io.WriteString(w, `{"tracker":{"id":"trk_1"}}`)
		case r.URL.Path == "/carrier_types":
			_, _ = io.WriteString(w, `{"carrier_types":[{"type":"USPS"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"easypost.create_address", map[string]any{"street1": "1 Main", "city": "NY", "verify": true}},
		{"easypost.get_address", map[string]any{"address_id": "adr_1"}},
		{"easypost.create_tracker", map[string]any{"tracking_code": "9400", "carrier": "USPS"}},
		{"easypost.get_tracker", map[string]any{"tracker_id": "trk_1"}},
		{"easypost.list_trackers", map[string]any{"tracking_codes": []any{"9400", "9401"}, "page_size": 5}},
		{"easypost.list_carrier_types", nil},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if authorization != "Basic "+base64.StdEncoding.EncodeToString([]byte("s3cr3t-key:")) {
		t.Fatalf("authorization = %q", authorization)
	}
	if !strings.Contains(listQuery, "tracking_codes%5B%5D=9400") || !strings.Contains(listQuery, "page_size=5") {
		t.Fatalf("list query = %q", listQuery)
	}
}

func TestEasypostValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEasypostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"s3cr3t-key rejected"}}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"easypost.get_address", map[string]any{}},
		{"easypost.get_tracker", map[string]any{}},
		{"easypost.create_tracker", map[string]any{}},
		{"easypost.list_trackers", map[string]any{"tracking_codes": "bad"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easypost.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "easypost.list_carrier_types", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easypost.list_carrier_types", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEasypostProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"auth":"`+r.Header.Get("authorization")+`","key":"s3cr3t-key"}`)
	})
	proxy := NewEasypostProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/carrier_types",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
