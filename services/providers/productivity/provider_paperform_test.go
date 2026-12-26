package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const paperformTestCredentials = `{"apiKey":"paperform-secret"}`

func newPaperformTestExecutor(t *testing.T, handler http.HandlerFunc) *paperformExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPaperformExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPaperformActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery string
		wantKey   string
	}{
		{action: "paperform.list_forms", input: map[string]any{"search": "contact", "limit": 10}, wantPath: "/forms", wantQuery: "limit=10&search=contact", wantKey: "forms"},
		{action: "paperform.get_form", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc", wantKey: "form"},
		{action: "paperform.list_form_fields", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc/fields", wantKey: "fields"},
		{action: "paperform.get_form_field", input: map[string]any{"slug_or_id": "abc", "field_key": "email"}, wantPath: "/forms/abc/fields/email", wantKey: "field"},
		{action: "paperform.list_form_submissions", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc/submissions", wantKey: "submissions"},
		{action: "paperform.get_form_submission", input: map[string]any{"slug_or_id": "abc", "id": "S1"}, wantPath: "/forms/abc/submissions/S1", wantKey: "submission"},
		{action: "paperform.get_submission", input: map[string]any{"id": "S1"}, wantPath: "/submissions/S1", wantKey: "submission"},
		{action: "paperform.list_form_partial_submissions", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc/partial-submissions", wantKey: "partial_submissions"},
		{action: "paperform.get_form_partial_submission", input: map[string]any{"slug_or_id": "abc", "id": "P1"}, wantPath: "/forms/abc/partial-submissions/P1", wantKey: "partial_submission"},
		{action: "paperform.get_partial_submission", input: map[string]any{"id": "P1"}, wantPath: "/partial-submissions/P1", wantKey: "partial_submission"},
		{action: "paperform.list_form_products", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc/products", wantKey: "products"},
		{action: "paperform.get_form_product", input: map[string]any{"slug_or_id": "abc", "product_sku": "SKU1"}, wantPath: "/forms/abc/products/SKU1", wantKey: "product"},
		{action: "paperform.list_form_coupons", input: map[string]any{"slug_or_id": "abc"}, wantPath: "/forms/abc/coupons", wantKey: "coupons"},
		{action: "paperform.get_form_coupon", input: map[string]any{"slug_or_id": "abc", "code": "SAVE"}, wantPath: "/forms/abc/coupons/SAVE", wantKey: "coupon"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPaperformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer paperform-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(`{"results":{"form":{"id":"F1"},"field":{"key":"email"},"submission":{"id":"S1"},"partial-submission":{"id":"P1"},"products":[{"sku":"SKU1"}],"coupon":{"code":"SAVE"},"forms":[],"fields":[],"submissions":[],"partial-submissions":[],"coupons":[]},"total":0,"has_more":false,"limit":10,"skip":0}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paperformTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %q", out, tc.wantKey)
			}
		})
	}
}

func TestPaperformValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPaperformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"paperform-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.list_forms", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.get_form", Credentials: paperformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.get_form_field", Credentials: paperformTestCredentials, Input: map[string]any{"slug_or_id": "abc"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.list_forms", Credentials: paperformTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "paperform-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.unknown", Credentials: paperformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPaperformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperform.list_forms", Credentials: paperformTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
