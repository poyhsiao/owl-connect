package social

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bilibiliTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer","metadata":{"oauthClientId":"client-1","oauthClientSecretExtra":{"appSecret":"test-app-secret"}}}`

func newBilibiliTestExecutor(t *testing.T, handler http.HandlerFunc) *bilibiliExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBilibiliExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestBilibiliActions(t *testing.T) {
	t.Parallel()

	executor := newBilibiliTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("access-token") != "test-secret" || r.Header.Get("x-bili-accesskeyid") != "client-1" {
			t.Errorf("missing bilibili auth headers: token=%q keyid=%q", r.Header.Get("access-token"), r.Header.Get("x-bili-accesskeyid"))
		}
		var lines []string
		for name, values := range r.Header {
			key := strings.ToLower(name)
			if strings.HasPrefix(key, "x-bili-") && len(values) > 0 {
				lines = append(lines, key+":"+values[0])
			}
		}
		sort.Strings(lines)
		mac := hmac.New(sha256.New, []byte("test-app-secret"))
		_, _ = mac.Write([]byte(strings.Join(lines, "\n")))
		if r.Header.Get("authorization") != hex.EncodeToString(mac.Sum(nil)) {
			t.Errorf("invalid signature: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/user/account/info"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"name":"alice","openid":"o1"}}`))
		case strings.HasSuffix(r.URL.Path, "/archive/viewlist"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"resource_id":"r1"}],"page":{"pn":1}}}`))
		case strings.HasSuffix(r.URL.Path, "/article/add"):
			_ = r.ParseForm()
			if r.Form.Get("title") != "hello" {
				t.Errorf("article form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":42}}`))
		case strings.HasSuffix(r.URL.Path, "/archive/view"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"resource_id":"r1","title":"old","tid":1}}`))
		case strings.HasSuffix(r.URL.Path, "/archive/edit"):
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true}}`))
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		check  func(*testing.T, any)
	}{
		{action: "bilibili.get_user_info", input: map[string]any{}, check: func(t *testing.T, out any) {
			record, _ := out.(map[string]any)
			if record["name"] != "alice" {
				t.Fatalf("user info = %#v", out)
			}
		}},
		{action: "bilibili.list_archives", input: map[string]any{"pn": 1}, check: func(t *testing.T, out any) {
			record, _ := out.(map[string]any)
			if record["list"] == nil {
				t.Fatalf("archives = %#v", out)
			}
		}},
		{action: "bilibili.submit_article", input: map[string]any{
			"title": "hello", "categoryId": 1, "templateId": 2, "summary": "s", "content": "c",
		}, check: func(t *testing.T, out any) {
			record, _ := out.(map[string]any)
			if record["articleId"] != int64(42) {
				t.Fatalf("submit_article = %#v", out)
			}
		}},
		{action: "bilibili.edit_archive", input: map[string]any{"resourceId": "r1", "title": "new"}, check: func(t *testing.T, out any) {
			record, _ := out.(map[string]any)
			if record["resourceId"] != "r1" {
				t.Fatalf("edit_archive = %#v", out)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: bilibiliTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			tc.check(t, result)
		})
	}
}

func TestBilibiliValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newBilibiliTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bilibili.get_user_info", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.get_user_info", Credentials: `{"accessToken":"test-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.get_archive", Credentials: bilibiliTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.submit_article", Credentials: bilibiliTestCredentials,
		Input: map[string]any{"title": "x", "categoryId": 1, "templateId": 2, "summary": "s", "content": "c",
			"bannerUrl": "https://i0.hdslb.com/a.jpg", "topVideoBvid": "BV1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.unknown", Credentials: bilibiliTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	expired := newBilibiliTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":-101,"message":"test-secret expired"}`))
	})
	_, err = expired.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.get_user_info", Credentials: bilibiliTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("credential error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	limited := newBilibiliTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":127009,"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.get_user_info", Credentials: bilibiliTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("rate limit error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newBilibiliTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"test-secret upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bilibili.get_user_info", Credentials: bilibiliTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("upstream error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
