package social

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ayrshareTestCredentials = `{"apiKey":"secret","profileKey":"profile-1"}`

func newAyrshareTestExecutor(t *testing.T, handler http.HandlerFunc) *ayrshareExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &ayrshareExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAyrshareGetUserProfile(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/user" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.Header.Get("profile-key"); got != "profile-1" {
			t.Fatalf("profile-key = %q", got)
		}
		if got := r.URL.Query().Get("instagramDetails"); got != "true" {
			t.Fatalf("instagramDetails = %q", got)
		}
		_, _ = io.WriteString(w, `{"activeSocialAccounts":["twitter","linkedin"],"displayNames":[{"platform":"twitter","displayName":"Acme"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.get_user_profile",
		Credentials: ayrshareTestCredentials,
		Input:       map[string]any{"instagramDetails": true},
	})
	if err != nil {
		t.Fatalf("get_user_profile: %v", err)
	}
	result := out.(map[string]any)
	accounts := result["activeSocialAccounts"].([]string)
	if len(accounts) != 2 || accounts[0] != "twitter" {
		t.Fatalf("activeSocialAccounts = %#v", accounts)
	}
	if len(result["displayNames"].([]any)) != 1 {
		t.Fatalf("displayNames = %#v", result["displayNames"])
	}
}

func TestAyrsharePublishPost(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/post" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if body["post"] != "hello" {
			t.Fatalf("post = %#v", body["post"])
		}
		if len(body["platforms"].([]any)) != 1 {
			t.Fatalf("platforms = %#v", body["platforms"])
		}
		if len(body["mediaUrls"].([]any)) != 1 || body["isVideo"] != true {
			t.Fatalf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"status":"success","id":"p1","postIds":[{"platform":"twitter","id":"t1"}],"errors":[]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.publish_post",
		Credentials: ayrshareTestCredentials,
		Input: map[string]any{
			"post":      "hello",
			"platforms": []any{"twitter"},
			"mediaUrls": []any{"https://example.com/a.png"},
			"isVideo":   true,
		},
	})
	if err != nil {
		t.Fatalf("publish_post: %v", err)
	}
	result := out.(map[string]any)
	if result["status"] != "success" || result["id"] != "p1" {
		t.Fatalf("result = %#v", result)
	}
	if len(result["postIds"].([]any)) != 1 {
		t.Fatalf("postIds = %#v", result["postIds"])
	}
}

func TestAyrshareCheckPostLength(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/post/checkPostWeight" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"twitterValid":true,"linkedinValid":false,"twitterWeightedLength":12,"linkedinWeightedLength":3000,"maxCharLimits":{"twitter":280}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.check_post_length",
		Credentials: ayrshareTestCredentials,
		Input:       map[string]any{"post": "hello"},
	})
	if err != nil {
		t.Fatalf("check_post_length: %v", err)
	}
	result := out.(map[string]any)
	valid := result["validByPlatform"].(map[string]any)
	if valid["twitter"] != true || valid["linkedin"] != false {
		t.Fatalf("validByPlatform = %#v", valid)
	}
	weighted := result["weightedLengthByPlatform"].(map[string]any)
	if weighted["twitter"] != float64(12) {
		t.Fatalf("weightedLengthByPlatform = %#v", weighted)
	}
	if result["maxCharLimits"].(map[string]any)["twitter"] != float64(280) {
		t.Fatalf("maxCharLimits = %#v", result["maxCharLimits"])
	}
}

func TestAyrshareVerifyMediaURL(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if body["mediaUrl"] != "https://example.com/a.png" {
			t.Fatalf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"status":"success","statusCode":200,"statusText":"OK","contentType":"image/png"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.verify_media_url",
		Credentials: ayrshareTestCredentials,
		Input:       map[string]any{"mediaUrl": "https://example.com/a.png"},
	})
	if err != nil {
		t.Fatalf("verify_media_url: %v", err)
	}
	result := out.(map[string]any)
	if result["exists"] != true || result["statusCode"] != 200 || result["contentType"] != "image/png" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAyrshareInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request %s", r.URL.Path)
	})

	for _, tc := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"get post id", "ayrshare.get_post", map[string]any{}},
		{"delete post", "ayrshare.delete_post", map[string]any{}},
		{"update post id", "ayrshare.update_post", map[string]any{"notes": "x"}},
		{"update post field", "ayrshare.update_post", map[string]any{"id": "p1"}},
		{"retry post", "ayrshare.retry_post", map[string]any{}},
		{"verify media url", "ayrshare.verify_media_url", map[string]any{}},
		{"analytics id", "ayrshare.get_post_analytics", map[string]any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: ayrshareTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAyrshareUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad post"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusNotFound, `{}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ayrshare.get_user_profile",
				Credentials: ayrshareTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAyrshareInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.get_user_profile",
		Credentials: ayrshareTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAyrshareRedactsProfileKeyInError(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"invalid secret / profile-1"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ayrshare.get_user_profile",
		Credentials: ayrshareTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "profile-1") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("credentials leaked in error: %v", err)
	}
}

func TestAyrshareCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAyrshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ayrshare.get_user_profile",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
