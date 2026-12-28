package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kuaimaiTestCredentials = `{"appKey":"test-app-key","appSecret":"test-app-secret","accessToken":"test-access-token","refreshToken":"test-refresh-token"}`

func newKuaimaiTestExecutor(t *testing.T, handler http.HandlerFunc) *kuaimaiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewKuaimaiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestKuaimaiActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{action: "kuaimai.refresh_session", key: "session", input: map[string]any{}},
		{action: "kuaimai.list_warehouses", key: "warehouses", input: map[string]any{"code": "WH1"}},
		{action: "kuaimai.list_shops", key: "shops", input: map[string]any{"pageNo": 1}},
		{action: "kuaimai.list_products", key: "products", input: map[string]any{"includePurchaseLinks": true}},
		{action: "kuaimai.get_product", key: "product", input: map[string]any{"systemProductId": "7"}},
		{action: "kuaimai.list_inventory", key: "inventory", input: map[string]any{"merchantProductCode": "P1"}},
		{action: "kuaimai.list_orders", key: "orders", input: map[string]any{"systemOrderIds": []any{"1", "2"}}},
		{action: "kuaimai.list_sales_stockouts", key: "stockouts", input: map[string]any{"statuses": []any{"WAIT_SELLER_SEND_GOODS"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/router" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if err := r.ParseForm(); err != nil {
					t.Fatalf("ParseForm: %v", err)
				}
				form := r.PostForm
				if form.Get("appKey") != "test-app-key" || form.Get("session") != "test-access-token" ||
					form.Get("sign_method") != "hmac-sha256" || form.Get("format") != "json" || form.Get("version") != "1.0" {
					t.Errorf("missing signed form fields: %v", form)
				}
				expected := map[string]string{}
				for key, values := range form {
					if key != "sign" && len(values) > 0 {
						expected[key] = values[0]
					}
				}
				if form.Get("sign") != kuaimaiSignature(expected, "test-app-secret") {
					t.Errorf("sign mismatch for %s", tc.action)
				}
				w.Header().Set("content-type", "application/json")
				switch tc.action {
				case "kuaimai.refresh_session":
					_, _ = w.Write([]byte(`{"success":true,"session":{"accessToken":"new-token"}}`))
				case "kuaimai.get_product":
					_, _ = w.Write([]byte(`{"success":true,"item":{"id":"7"}}`))
				case "kuaimai.list_warehouses":
					_, _ = w.Write([]byte(`{"success":true,"list":[{"id":"W1"}]}`))
				case "kuaimai.list_shops":
					_, _ = w.Write([]byte(`{"success":true,"list":[{"id":"S1"}]}`))
				case "kuaimai.list_products":
					_, _ = w.Write([]byte(`{"success":true,"items":[{"id":"P1"}],"total":1,"hasNext":false}`))
				case "kuaimai.list_inventory":
					_, _ = w.Write([]byte(`{"success":true,"stockStatusVoList":[{"sku":"A"}],"total":1}`))
				case "kuaimai.list_orders":
					_, _ = w.Write([]byte(`{"success":true,"list":[{"tid":"1"}],"total":1}`))
				case "kuaimai.list_sales_stockouts":
					_, _ = w.Write([]byte(`{"success":true,"list":[{"sid":"2"}],"total":1}`))
				}
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: kuaimaiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			switch tc.action {
			case "kuaimai.refresh_session":
				session, ok := record["session"].(map[string]any)
				if !ok || session["accessToken"] != "new-token" {
					t.Fatalf("unexpected session: %#v", record)
				}
			case "kuaimai.get_product":
				product, ok := record["product"].(map[string]any)
				if !ok || product["id"] != "7" {
					t.Fatalf("unexpected product: %#v", record)
				}
			default:
				items, ok := record[tc.key].([]any)
				if !ok || len(items) != 1 {
					t.Fatalf("Execute(%s) = %#v", tc.action, result)
				}
			}
		})
	}
}

func TestKuaimaiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"list":[]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kuaimai.list_warehouses", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kuaimai.list_warehouses", Credentials: `{"appKey":"a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kuaimai.unknown", Credentials: kuaimaiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	bad := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"success":false,"code":"429","msg":"test-app-secret quota"}`))
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kuaimai.list_warehouses", Credentials: kuaimaiTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "test-app-secret") || strings.Contains(err.Error(), "test-access-token") {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	failed := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"success":false,"code":"1001","msg":"invalid session"}`))
	})
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kuaimai.list_warehouses", Credentials: kuaimaiTestCredentials,
	})
	if err == nil || !strings.Contains(err.Error(), "[1001] invalid session") {
		t.Fatalf("error = %v", err)
	}

	invalid := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})
	_, err = invalid.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kuaimai.list_warehouses", Credentials: kuaimaiTestCredentials,
	})
	if err == nil {
		t.Fatal("expected error on invalid JSON")
	}

	// Verify the signed form encodes the mapped query parameters for trade actions.
	var captured url.Values
	signed := newKuaimaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		captured = r.PostForm
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"list":[],"total":0}`))
	})
	_, err = signed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kuaimai.list_orders",
		Credentials: kuaimaiTestCredentials,
		Input: map[string]any{
			"systemOrderIds": []any{"10", "11"},
			"shopIds":        []any{"3"},
			"archived":       true,
			"useCursor":      true,
		},
	})
	if err != nil {
		t.Fatalf("Execute(list_orders): %v", err)
	}
	if captured.Get("sid") != "10,11" || captured.Get("userIds") != "3" ||
		captured.Get("queryType") != "1" || captured.Get("useHasNext") != "true" {
		t.Fatalf("unexpected trade params: %v", captured)
	}
}
