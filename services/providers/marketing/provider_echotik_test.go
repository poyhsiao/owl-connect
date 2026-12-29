package marketing

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const echotikCredentials = `{"username":"echotik-user","password":"echotik-secret"}`

func newEchoTikTestExecutor(t *testing.T, handler http.HandlerFunc) *echotikExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEchoTikExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestEchoTikActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newEchoTikTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("echotik-user:echotik-secret"))
		if r.Header.Get("authorization") != want {
			t.Errorf("authorization = %q, want %q", r.Header.Get("authorization"), want)
		}
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","requestId":"req-1","data":[{"id":"x"}]}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"echotik.list_product_categories", map[string]any{"level": 1, "language": "en-US"}, "/echotik/category/l1?language=en-US"},
		{"echotik.resolve_product_id", map[string]any{"shareUrl": "https://www.tiktok.com/@x/video/123"}, "/realtime/extract_product_id?share_url="},
		{"echotik.list_products", map[string]any{"region": "US", "page": 1, "pageSize": 20}, "/echotik/product/list?"},
		{"echotik.get_product_details", map[string]any{"productIds": []any{"p1", "p2"}}, "/echotik/product/detail?product_ids=p1%2Cp2"},
		{"echotik.list_product_comments", map[string]any{"productId": "p1"}, "/echotik/product/comment?product_id=p1"},
		{"echotik.get_category_overview", map[string]any{"categoryId": "c1"}, "/echotik/category/product/detail?category_id=c1"},
		{"echotik.get_shop_details", map[string]any{"shopId": "s1"}, "/echotik/seller/detail?shop_id=s1"},
		{"echotik.get_video_details", map[string]any{"videoIds": []any{"v1"}}, "/echotik/video/detail?video_ids=v1"},
		{"echotik.get_live_details", map[string]any{"roomIds": []any{"r1"}}, "/echotik/live/detail?room_ids=r1"},
		{"echotik.get_influencer_details", map[string]any{"userIds": []any{"u1"}}, "/echotik/influencer/detail?"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: echotikCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["requestId"] != "req-1" {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestEchoTikErrors(t *testing.T) {
	t.Parallel()
	executor := newEchoTikTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":500,"message":"echotik-secret rejected"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "echotik.list_products", Credentials: echotikCredentials, Input: map[string]any{"region": "US"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "echotik-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "echotik.list_products", map[string]any{"region": "US"}, contract.ErrCredentialInvalid.Code},
		{`{"username":"u"}`, "echotik.list_products", map[string]any{"region": "US"}, contract.ErrCredentialInvalid.Code},
		{echotikCredentials, "echotik.list_product_categories", map[string]any{"level": 9, "language": "en-US"}, contract.ErrInvalidInput.Code},
		{echotikCredentials, "echotik.resolve_product_id", map[string]any{"shareUrl": "https://example.test/1"}, contract.ErrInvalidInput.Code},
		{echotikCredentials, "echotik.list_products", map[string]any{}, contract.ErrInvalidInput.Code},
		{echotikCredentials, "echotik.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
