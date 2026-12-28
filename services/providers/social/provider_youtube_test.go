package social

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const youtubeTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newYoutubeTestExecutor(t *testing.T, handler http.HandlerFunc) *YoutubeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewYoutubeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestYoutubeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{action: "youtube.search", input: map[string]any{"q": "golang", "type": []any{"video", "channel"}, "maxResults": 5}, method: http.MethodGet, path: "/search", query: "q=golang&type=video%2Cchannel"},
		{action: "youtube.list_videos", input: map[string]any{"ids": []any{"v1", "v2"}, "part": []any{"snippet"}}, method: http.MethodGet, path: "/videos", query: "id=v1%2Cv2"},
		{action: "youtube.list_playlists", input: map[string]any{"mine": true}, method: http.MethodGet, path: "/playlists", query: "mine=true"},
		{action: "youtube.create_playlist", input: map[string]any{"title": "Demo"}, method: http.MethodPost, path: "/playlists", query: "part=snippet%2Cstatus"},
		{action: "youtube.update_video", input: map[string]any{"videoId": "v1", "title": "Demo"}, method: http.MethodPut, path: "/videos", query: "part=snippet%2Cstatus"},
		{action: "youtube.post_comment", input: map[string]any{"videoId": "v1", "channelId": "c1", "textOriginal": "hi"}, method: http.MethodPost, path: "/commentThreads", query: "part=snippet"},
		{action: "youtube.delete_video", input: map[string]any{"videoId": "v1"}, method: http.MethodDelete, path: "/videos", query: "id=v1"},
		{action: "youtube.list_i18n_regions", input: map[string]any{"hl": "en"}, method: http.MethodGet, path: "/i18nRegions", query: "hl=en"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newYoutubeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				if r.Method != tc.method || r.URL.Path != tc.path || !strings.Contains(r.URL.RawQuery, tc.query) {
					t.Errorf("request = %s %s?%s, want %s %s with %s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: youtubeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestYoutubeTokenExchange(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			if r.Form.Get("client_id") != "client-id" || r.Form.Get("client_secret") != "client-secret" {
				t.Errorf("unexpected client credentials: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer minted-secret" {
			t.Errorf("missing exchanged bearer auth: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	executor := NewYoutubeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "youtube.search",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"q": "golang"},
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
	record, ok := result.(map[string]any)
	if !ok || record["ok"] != true {
		t.Fatalf("token exchange result = %#v", result)
	}

	badServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_description":"client-secret rejected"}`))
	})
	bad := NewYoutubeExecutor()
	bad.client, bad.baseURL = badServer.Client(), badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "youtube.search",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"q": "golang"},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestYoutubeUploadActions(t *testing.T) {
	t.Parallel()
	var putBytes, base string
	executor := newYoutubeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		isMediaSource := r.URL.Path == "/media.mp4" || r.URL.Path == "/thumb.png" || r.URL.Path == "/caption.vtt"
		if !isMediaSource && r.Header.Get("authorization") != "Bearer test-secret" {
			t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/media.mp4":
			_, _ = w.Write([]byte("video-bytes"))
		case r.URL.Path == "/thumb.png":
			_, _ = w.Write([]byte("image-bytes"))
		case r.URL.Path == "/caption.vtt":
			_, _ = w.Write([]byte("WEBVTT\n"))
		case r.URL.Path == "/upload/youtube/v3/videos" && r.Method == http.MethodPost:
			if r.Header.Get("x-upload-content-length") != "11" || r.Header.Get("x-upload-content-type") != "video/mp4" {
				t.Errorf("unexpected session headers: %v", r.Header)
			}
			w.Header().Set("location", base+"/upload/session")
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"session":"ready"}`))
		case r.URL.Path == "/upload/session" && r.Method == http.MethodPut:
			putBytes = string(raw)
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"id":"new-video"}`))
		case r.URL.Path == "/upload/youtube/v3/thumbnails/set":
			if string(raw) != "image-bytes" {
				t.Errorf("thumbnail bytes = %q", string(raw))
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/upload/youtube/v3/captions":
			if !strings.Contains(string(raw), "WEBVTT") || !strings.Contains(r.Header.Get("content-type"), "multipart/related") {
				t.Errorf("caption multipart = %q %q", r.Header.Get("content-type"), string(raw))
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"id":"caption-1"}`))
		case r.URL.Path == "/captions/caption-1":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("WEBVTT\n00:00:00.000 --> 00:00:01.000\nhello"))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})
	base = executor.baseURL
	serverURL := base

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "youtube.upload_video_from_url",
		Credentials: youtubeTestCredentials,
		Input:       map[string]any{"mediaUrl": serverURL + "/media.mp4", "title": "Demo", "mimeType": "video/mp4"},
	})
	if err != nil {
		t.Fatalf("upload_video_from_url failed: %v", err)
	}
	if putBytes != "video-bytes" {
		t.Fatalf("resumable upload bytes = %q", putBytes)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "youtube.set_thumbnail_from_url", Credentials: youtubeTestCredentials,
		Input: map[string]any{"imageUrl": serverURL + "/thumb.png", "videoId": "v1", "mimeType": "image/png"},
	}); err != nil {
		t.Fatalf("set_thumbnail_from_url failed: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "youtube.upload_caption_from_url", Credentials: youtubeTestCredentials,
		Input: map[string]any{"captionUrl": serverURL + "/caption.vtt", "videoId": "v1", "language": "en"},
	}); err != nil {
		t.Fatalf("upload_caption_from_url failed: %v", err)
	}
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "youtube.download_caption", Credentials: youtubeTestCredentials,
		Input: map[string]any{"captionId": "caption-1"},
	})
	if err != nil {
		t.Fatalf("download_caption failed: %v", err)
	}
	record, _ := result.(map[string]any)
	caption, _ := record["caption"].(map[string]any)
	if caption["content"] != "WEBVTT\n00:00:00.000 --> 00:00:01.000\nhello" {
		t.Fatalf("caption content = %#v", caption["content"])
	}
}

func TestYoutubeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newYoutubeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.search", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.search", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.search", Credentials: youtubeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.list_videos", Credentials: youtubeTestCredentials, Input: map[string]any{}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.update_caption", Credentials: youtubeTestCredentials, Input: map[string]any{"captionId": "c1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.upload_video_from_url", Credentials: youtubeTestCredentials, Input: map[string]any{"mediaUrl": "ftp://example.com/v.mp4", "title": "Demo"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube" + ".unknown", Credentials: youtubeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newYoutubeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.search", Credentials: youtubeTestCredentials, Input: map[string]any{"q": "golang"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newYoutubeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "youtube.search", Credentials: youtubeTestCredentials, Input: map[string]any{"q": "golang"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
