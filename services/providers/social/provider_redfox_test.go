package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const redfoxTestCredentials = `{"apiKey":"redfox-secret"}`

func newRedfoxTestExecutor(t *testing.T, handler http.HandlerFunc) *redfoxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRedfoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRedfoxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
	}{
		{"redfox.search_douyin_users", map[string]any{"keyword": "cat"}, http.MethodPost, "/story/api/dyData/searchUser"},
		{"redfox.search_douyin_users_broad", map[string]any{"keyword": "cat"}, http.MethodPost, "/story/api/dy/data/searchAccount"},
		{"redfox.list_xiaohongshu_weekly_viral_notes", map[string]any{"rankDate": "2026-01-01", "category": "all"}, http.MethodGet, "/story/api/cozeSkill/getXhsCozeSkillDataSeven"},
		{"redfox.get_wechat_article_by_url", map[string]any{"articleUrl": "https://example.com"}, http.MethodPost, "/story/api/gzh/ability/temp/article/content"},
		{"redfox.get_account_balance", nil, http.MethodGet, "/story/web/points/api-key/balance"},
		{"redfox.submit_douyin_transcription", map[string]any{"url": "https://example.com"}, http.MethodPost, "/story/api/parseWork/audioTextExtract/submit/douyin"},
		{"redfox.get_douyin_transcription", map[string]any{"taskId": "t1"}, http.MethodPost, "/story/api/parseWork/audioTextExtract/result/douyin"},
		{"redfox.submit_seedream_pro_generation", map[string]any{"prompt": "cat", "size": "1:1"}, http.MethodPost, "/story/api/parseWork/imageGen/arkProSubmit"},
		{"redfox.search_dongchedi_users", map[string]any{"keyword": "car"}, http.MethodPost, "/story/api/dongchedi/searchUser"},
		{"redfox.list_weibo_hot_searches", nil, http.MethodPost, "/story/api/weibo/ability/hotSearch"},
	}

	for _, tc := range cases {
		executor := newRedfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("REDFOX_API_KEY") != "redfox-secret" {
				t.Errorf("%s: missing REDFOX_API_KEY", tc.action)
			}
			if r.Method == http.MethodGet && r.URL.Query().Get("apiKey") != "redfox-secret" {
				t.Errorf("%s: missing apiKey query", tc.action)
			}
			w.Header().Set("content-type", "application/json")
			switch tc.action {
			case "redfox.search_douyin_users_broad", "redfox.list_weibo_hot_searches":
				_, _ = w.Write([]byte(`[{"id":1}]`))
			case "redfox.get_wechat_article_by_url":
				_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{"title":"A"}}`))
			case "redfox.submit_douyin_transcription":
				_, _ = w.Write([]byte(`{"code":2000,"msg":"ok","data":{"taskId":"t1"}}`))
			case "redfox.get_douyin_transcription":
				_, _ = w.Write([]byte(`{"code":2000,"msg":"ok","data":{"status":"done"}}`))
			case "redfox.submit_seedream_pro_generation":
				_, _ = w.Write([]byte(`{"code":2000,"msg":"ok","data":{"taskId":"t1","imageUrls":"[\"https://example.com/a.png\"]"}}`))
			default:
				_, _ = w.Write([]byte(`{"code":2000,"msg":"ok","data":{"items":[]}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: redfoxTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		wantCode := 2000
		if tc.action == "redfox.get_wechat_article_by_url" {
			wantCode = 200
		}
		if !ok || record["code"] != wantCode {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if tc.action == "redfox.submit_seedream_pro_generation" {
			data, _ := record["data"].(map[string]any)
			if _, ok := data["imageUrls"].([]any); !ok {
				t.Fatalf("imageUrls not parsed: %#v", data)
			}
		}
	}
}

func TestRedfoxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRedfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"msg":"invalid redfox-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "redfox.get_account_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "redfox.unknown", Credentials: redfoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "redfox.submit_seedance_video_generation", Credentials: redfoxTestCredentials,
		Input: map[string]any{"prompt": "cat", "duration": 5, "generateAudio": false, "returnLastFrame": false,
			"imageWithRoles": []any{map[string]any{"role": "first_frame"}, map[string]any{"role": "first_frame"}}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "redfox.get_account_balance", Credentials: redfoxTestCredentials})
	if err == nil || strings.Contains(err.Error(), "redfox-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}

	limited := newRedfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":429,"msg":"rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "redfox.get_account_balance", Credentials: redfoxTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
