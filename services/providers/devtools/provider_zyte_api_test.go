package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zyteAPITestCredentials = `{"apiKey":"secret"}`

func newZyteAPITestExecutor(t *testing.T, handler http.HandlerFunc) *ZyteAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &ZyteAPIExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestZyteAPIActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     string
		input      map[string]any
		field      string
		wantOption string
		payload    string
	}{
		{
			name:    "fetch browser html",
			action:  "zyte_api.fetch_browser_html",
			input:   map[string]any{"url": "https://example.com/page", "ipType": "residential"},
			field:   "browserHtml",
			payload: `{"url":"https://example.com/page","statusCode":200,"browserHtml":"<html/>"}`,
		},
		{
			name:       "extract product",
			action:     "zyte_api.extract_product",
			input:      map[string]any{"url": "https://example.com/page", "extractFrom": "httpResponseBody"},
			field:      "product",
			wantOption: "productOptions",
			payload:    `{"url":"https://example.com/page","product":{"name":"Widget"}}`,
		},
		{
			name:    "extract article",
			action:  "zyte_api.extract_article",
			input:   map[string]any{"url": "https://example.com/page"},
			field:   "article",
			payload: `{"url":"https://example.com/page","article":{"headline":"News"}}`,
		},
		{
			name:    "extract page content",
			action:  "zyte_api.extract_page_content",
			input:   map[string]any{"url": "https://example.com/page"},
			field:   "pageContent",
			payload: `{"url":"https://example.com/page","pageContent":{"text":"hi"}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/extract" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &request)
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: zyteAPITestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if request[test.field] != true {
				t.Errorf("body[%s] = %#v, want true", test.field, request[test.field])
			}
			if test.wantOption != "" {
				options, ok := request[test.wantOption].(map[string]any)
				if !ok || options["extractFrom"] != "httpResponseBody" {
					t.Errorf("body[%s] = %#v", test.wantOption, request[test.wantOption])
				}
			}
			if test.action == "zyte_api.fetch_browser_html" {
				if request["ipType"] != "residential" {
					t.Errorf("ipType = %#v", request["ipType"])
				}
			}
			record := out.(map[string]any)
			if record["url"] != "https://example.com/page" {
				t.Errorf("output = %#v", record)
			}
			if _, ok := record[test.field]; !ok {
				t.Errorf("output = %#v, want %s", record, test.field)
			}
		})
	}
}

func TestZyteAPIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Zyte API")
	})

	for _, input := range []map[string]any{
		{},
		{"url": "ftp://example.com"},
		{"url": "https://user:pass@example.com"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "zyte_api.fetch_browser_html",
			Credentials: zyteAPITestCredentials,
			Input:       input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestZyteAPIMalformedResponse(t *testing.T) {
	t.Parallel()

	tests := []string{
		`{"browserHtml":"<html/>"}`,
		`{"url":"https://example.com"}`,
		`{"url":"https://example.com","browserHtml":42}`,
	}
	for _, payload := range tests {
		executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, payload)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "zyte_api.fetch_browser_html",
			Credentials: zyteAPITestCredentials,
			Input:       map[string]any{"url": "https://example.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestZyteAPIUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"unavailable", http.StatusServiceUnavailable, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"detail":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "zyte_api.fetch_browser_html",
				Credentials: zyteAPITestCredentials,
				Input:       map[string]any{"url": "https://example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestZyteAPICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Zyte API")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "zyte_api.fetch_browser_html",
			Credentials: credentials,
			Input:       map[string]any{"url": "https://example.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestZyteAPIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newZyteAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Zyte API")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "zyte_api.search",
		Credentials: zyteAPITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
