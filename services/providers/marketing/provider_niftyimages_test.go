package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const niftyimagesTestCredentials = `{"apiKey":"nifty-secret"}`

func newNiftyimagesTestExecutor(t *testing.T, handler http.HandlerFunc) *niftyimagesExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNiftyimagesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNiftyimagesActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"niftyimages.list_images", map[string]any{"pageSize": 10, "pageNumber": 2}, "/Images", "pageNumber=2&pageSize=10", `[]`},
		{"niftyimages.get_image", map[string]any{"url": "https://example.com/a.png"}, "/Image", "url=https%3A%2F%2Fexample.com%2Fa.png", `{"url":"https://example.com/a.png"}`},
		{"niftyimages.get_image_stats", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-31"}, "/Images/AllStats", "endDate=2026-01-31&startDate=2026-01-01", `[]`},
		{"niftyimages.list_widgets", nil, "/Widgets", "", `[]`},
		{"niftyimages.get_widget_stats", map[string]any{"startDate": "2026-01-01"}, "/Widgets/AllStats", "startDate=2026-01-01", `[]`},
		{"niftyimages.list_widget_images", map[string]any{"widgetKey": "w1"}, "/Widgets/w1/Images", "", `[]`},
		{"niftyimages.list_widget_users", map[string]any{"widgetKey": "w1"}, "/Widgets/w1/Users", "", `[]`},
		{"niftyimages.get_widget_user_stats", map[string]any{"widgetKey": "w1", "user": "u1"}, "/Widgets/w1/Users/u1", "", `[]`},
		{"niftyimages.list_widget_user_images", map[string]any{"widgetKey": "w1", "user": "u1"}, "/Widgets/w1/Images/u1", "", `[]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNiftyimagesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("ApiKey") != "nifty-secret" {
					t.Errorf("missing ApiKey header")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: niftyimagesTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNiftyimagesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNiftyimagesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"Message":"nifty-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"niftyimages.get_image", map[string]any{}},
		{"niftyimages.list_widget_images", map[string]any{}},
		{"niftyimages.get_widget_user_stats", map[string]any{"widgetKey": "w1"}},
		{"niftyimages.list_widget_user_images", map[string]any{"widgetKey": "w1"}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: niftyimagesTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "niftyimages.list_widgets", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "niftyimages.list_widgets", Credentials: niftyimagesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nifty-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "niftyimages.unknown", Credentials: niftyimagesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNiftyimagesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "niftyimages.list_widgets", Credentials: niftyimagesTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
