package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const justoneapiTestCredentials = `{"apiKey":"secret"}`

func newJustoneapiTestExecutor(t *testing.T, handler http.HandlerFunc) *JustoneapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JustoneapiExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJustoneapiActions(t *testing.T) {
	t.Parallel()

	executor := newJustoneapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Get("token") != "secret" {
			t.Errorf("token = %q", r.URL.Query().Get("token"))
		}
		switch r.URL.Path {
		case "/api/taobao/get-item-detail/v9":
			if r.Method != http.MethodGet || r.URL.Query().Get("itemId") != "123" {
				t.Errorf("request = %s %s", r.Method, r.URL.String())
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"title":"Hat"}}`))
		case "/api/weixin/search-article/v2":
			if r.Method != http.MethodPost || r.Header.Get("content-type") != "application/x-www-form-urlencoded;charset=UTF-8" {
				t.Errorf("request = %s %s %s", r.Method, r.URL.String(), r.Header.Get("content-type"))
			}
			_ = r.ParseForm()
			if r.Form.Get("token") != "secret" || r.Form.Get("keyword") != "hat" {
				t.Errorf("form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[]}}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justoneapi.taobao_and_tmall_product_details", Credentials: justoneapiTestCredentials,
		Input: map[string]any{"itemId": "123"},
	})
	if err != nil || out.(map[string]any)["data"].(map[string]any)["title"] != "Hat" {
		t.Fatalf("taobao_and_tmall_product_details = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justoneapi.wechat_official_accounts_article_search", Credentials: justoneapiTestCredentials,
		Input: map[string]any{"keyword": "hat"},
	})
	if err != nil || func() bool { _, ok := out.(map[string]any)["data"].(map[string]any)["items"].([]any); return !ok }() {
		t.Fatalf("wechat_official_accounts_article_search = %#v, %v", out, err)
	}
}

func TestJustoneapiValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJustoneapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":100,"message":"token secret invalid"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justoneapi.taobao_and_tmall_product_details", Credentials: justoneapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "justoneapi.taobao_and_tmall_product_details", Credentials: credentials,
			Input: map[string]any{"itemId": "123"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justoneapi.taobao_and_tmall_product_details", Credentials: justoneapiTestCredentials,
		Input: map[string]any{"itemId": "123"},
	})
	providertest.RequireRuntimeStatus(t, err, "authorization_failed", http.StatusUnauthorized)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justoneapi.unknown", Credentials: justoneapiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
