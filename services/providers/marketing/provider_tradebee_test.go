package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tradebeeTestCredentials = `{"apiKey":"tradebee-secret"}`

func newTradebeeTestExecutor(t *testing.T, handler http.HandlerFunc) *tradebeeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTradebeeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTradebeeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		wantPath string
	}{
		{"tradebee.list_languages", "/languages"},
		{"tradebee.list_products", "/products/read"},
		{"tradebee.list_product_groups", "/productsgroup/read"},
		{"tradebee.list_blogs", "/blog/read"},
		{"tradebee.list_blog_groups", "/bloggroup/read"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTradebeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tradebee-secret" {
					t.Errorf("authorization = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					if tc.action != "tradebee.list_languages" && tc.action != "tradebee.list_product_groups" {
						t.Errorf("body decode: %v", err)
					}
				}
				if tc.action == "tradebee.list_products" {
					pagination, ok := body["pagination"].(map[string]any)
					if !ok || pagination["current_page"] != float64(1) || pagination["page_size"] != float64(5) {
						t.Errorf("pagination = %v", body["pagination"])
					}
				}
				_, _ = w.Write([]byte(`{"status":true,"data":{"items":[]}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tradebeeTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if _, ok := record["items"]; !ok {
				t.Fatalf("output = %v", record)
			}
		})
	}
}

func TestTradebeeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTradebeeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"msg":"tradebee-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tradebee.list_languages", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tradebee.list_languages", Credentials: tradebeeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tradebee-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tradebee.unknown", Credentials: tradebeeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
