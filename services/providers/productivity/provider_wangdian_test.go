package productivity

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wangdianTestCredential = `{"sid":"seller1","appKey":"app-key","appSecret":"app-secret"}`

func newWangdianTestExecutor(t *testing.T, handler http.HandlerFunc) *wangdianExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &wangdianExecutor{client: server.Client(), baseURL: server.URL}
}

func TestWangdianActions(t *testing.T) {
	t.Parallel()

	executor := newWangdianTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("content-type") != "application/x-www-form-urlencoded;charset=UTF-8" {
			t.Errorf("request = %s %s", r.Method, r.Header.Get("content-type"))
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		values := map[string]string{}
		for k, v := range r.PostForm {
			values[k] = v[0]
		}
		if values["sid"] != "seller1" || values["appkey"] != "app-key" || values["sign"] == "" || values["timestamp"] == "" {
			t.Errorf("signed body = %#v", values)
		}
		names := make([]string, 0, len(values))
		for name := range values {
			if name != "sign" {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		var canonical strings.Builder
		for _, name := range names {
			fmt.Fprintf(&canonical, "%02d-%s:%04d-%s;", len(name), name, len(values[name]), values[name])
		}
		sum := md5.Sum([]byte(strings.TrimSuffix(canonical.String(), ";") + "app-secret"))
		if values["sign"] != hex.EncodeToString(sum[:]) {
			t.Errorf("sign = %s, want %s", values["sign"], hex.EncodeToString(sum[:]))
		}
		switch r.URL.Path {
		case "/warehouse_query.php":
			if values["page_no"] != "0" || values["page_size"] != "1" {
				t.Errorf("paging = %#v", values)
			}
			_, _ = w.Write([]byte(`{"code":0,"warehouses":[{"warehouse_no":"W1"}],"total_count":1}`))
		case "/shop.php":
			_, _ = w.Write([]byte(`{"code":0,"shoplist":[{"shop_no":"S1"}]}`))
		case "/refund_query.php":
			_, _ = w.Write([]byte(`{"code":0,"message":"success"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wangdian.list_warehouses", Credentials: wangdianTestCredential,
		Input: map[string]any{"pageNo": 0, "pageSize": 1},
	})
	if err != nil {
		t.Fatalf("list_warehouses: %v", err)
	}
	record := out.(map[string]any)
	if len(record["warehouses"].([]any)) != 1 || record["totalCount"] != float64(1) {
		t.Fatalf("warehouses = %#v", record)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wangdian.list_shops", Credentials: wangdianTestCredential,
	})
	if err != nil || len(out.(map[string]any)["shops"].([]any)) != 1 {
		t.Fatalf("list_shops = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wangdian.list_refunds", Credentials: wangdianTestCredential,
	})
	if err != nil || len(out.(map[string]any)["refunds"].([]any)) != 0 {
		t.Fatalf("list_refunds = %#v, %v", out, err)
	}
}

func TestWangdianErrors(t *testing.T) {
	t.Parallel()

	executor := newWangdianTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":2100,"message":"sign error app-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wangdian.list_warehouses", Credentials: wangdianTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "authorization_failed")
	if strings.Contains(err.Error(), "app-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"sid":"s","appKey":"k"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wangdian.list_warehouses", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wangdian.unknown", Credentials: wangdianTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
