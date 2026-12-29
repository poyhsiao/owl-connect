package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func mcdonaldsTestServer(t *testing.T, fail bool) (*mcdonaldsExecutor, *[]string) {
	t.Helper()
	var seen []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path+" sign="+r.Header.Get("Sign"))
		if fail {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"success":false,"message":"signingKey secret-key rejected"}`))
			return
		}
		if r.Header.Get("AppId") != "app-1" || len(r.Header.Get("Sign")) != 32 || r.Header.Get("Version") != "1.0" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"message":"bad signature"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"items":["ok"]}}`))
	})
	executor := NewMcdonaldsCnExecutor()
	executor.client = server.Client()
	// DoProviderCall uses absolute URL; override request routing through a custom transport.
	executor.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme = "http"
		clone.URL.Host = strings.TrimPrefix(server.URL, "http://")
		clone.Host = ""

		return http.DefaultTransport.RoundTrip(clone)
	})

	return executor, &seen
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMcdonaldsCnCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor, seen := mcdonaldsTestServer(t, false)
	credentials := `{"appId":"app-1","merchantId":"m-1","signingKey":"secret-key","environment":"prod"}`
	ctx := context.Background()

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"mcdonalds_cn.get_cities", map[string]any{"getCurrent": "0"}},
		{"mcdonalds_cn.search_stores", map[string]any{"cityCode": "110000", "keyword": "麦当劳"}},
		{"mcdonalds_cn.get_store", map[string]any{"storeCode": "S1"}},
		{"mcdonalds_cn.get_store_business", map[string]any{"beCode": "B1"}},
		{"mcdonalds_cn.get_menu", map[string]any{"channelCode": "C1", "storeCode": "S1", "orderType": 1}},
		{"mcdonalds_cn.get_product_detail", map[string]any{"code": "P1", "channelCode": "C1", "daypartCode": "1", "orderType": "1", "storeCode": "S1"}},
		{"mcdonalds_cn.search_products", map[string]any{"keyword": "burger", "daypartCode": "1", "orderType": "1", "storeCode": "S1"}},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials})
		if err != nil || out.(map[string]any)["success"] != true {
			t.Fatalf("%s = %#v, %v", tc.action, out, err)
		}
	}
	if len(*seen) != 7 || !strings.Contains((*seen)[4], "POST /products/menu") {
		t.Fatalf("seen = %v", *seen)
	}
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mcdonalds_cn.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mcdonalds_cn.get_menu", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, bad := range []string{"", "not-json", `{"appId":"only"}`, `{"appId":"a","merchantId":"m","signingKey":"k","environment":"dev"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mcdonalds_cn.get_cities", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMcdonaldsCnUpstreamErrorRedaction(t *testing.T) {
	t.Parallel()
	executor, _ := mcdonaldsTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mcdonalds_cn.get_cities",
		Credentials: `{"appId":"app-1","merchantId":"m-1","signingKey":"secret-key"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("upstream error/redaction failed: %v", err)
	}
}
