package social

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestTwitterMediaActions(t *testing.T) {
	t.Parallel()
	var uploadBytes, uploadType, uploadCategory string
	var initializeBody map[string]any
	var segments []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/upload" && r.Method == http.MethodGet:
			if r.URL.Query().Get("command") != "STATUS" || r.URL.Query().Get("media_id") != "m1" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":{"id":"m1","processing_info":{"state":"in_progress","progress_percent":50}}}`)
		case r.URL.Path == "/upload" && r.Method == http.MethodPost:
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
				return
			}
			file, header, err := r.FormFile("media")
			if err != nil {
				t.Errorf("media part: %v", err)
				return
			}
			raw, _ := io.ReadAll(file)
			uploadBytes, uploadType = string(raw), header.Header.Get("Content-Type")
			uploadCategory = r.FormValue("media_category")
			_, _ = io.WriteString(w, `{"data":{"id":"m1","media_key":"k1","expires_after_secs":100,"size":3}}`)
		case r.URL.Path == "/upload/initialize":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &initializeBody)
			_, _ = io.WriteString(w, `{"data":{"id":"m2","media_key":"k2","expires_after_secs":200}}`)
		case r.URL.Path == "/upload/m2/append":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
				return
			}
			index, _ := strconv.Atoi(r.FormValue("segment_index"))
			segments = append(segments, index)
			_, _ = io.WriteString(w, `{"data":{}}`)
		case r.URL.Path == "/upload/m2/finalize":
			_, _ = io.WriteString(w, `{"data":{"id":"m2","processing_info":{"state":"succeeded","check_after_secs":5}}}`)
		case r.URL.Path == "/media":
			_, _ = io.WriteString(w, "0123456789")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &twitterExecutor{client: server.Client(), mediaUploadURL: server.URL + "/upload"}
	credentials := `{"userAccessToken":"user"}`
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twitter.upload_media",
		Input:       map[string]any{"mediaBase64": base64.StdEncoding.EncodeToString([]byte("abc")), "mimeType": "image/png", "mediaCategory": "tweet_image"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("upload media: %v", err)
	}
	if uploadBytes != "abc" || uploadType != "image/png" || uploadCategory != "tweet_image" {
		t.Fatalf("upload = %q %q %q", uploadBytes, uploadType, uploadCategory)
	}
	if out.(map[string]any)["id"] != "m1" || out.(map[string]any)["size"] != float64(3) {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twitter.get_media_upload_status",
		Input:       map[string]any{"mediaId": "m1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if out.(map[string]any)["state"] != "in_progress" || out.(map[string]any)["progressPercent"] != float64(50) {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "twitter.upload_large_media",
		Input: map[string]any{
			"mediaUrl": server.URL + "/media", "mimeType": "video/mp4", "mediaCategory": "tweet_video",
			"totalBytes": float64(10), "chunkSizeBytes": float64(4),
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("large media: %v", err)
	}
	if initializeBody["total_bytes"] != float64(10) || initializeBody["media_category"] != "tweet_video" {
		t.Fatalf("initialize = %#v", initializeBody)
	}
	if len(segments) != 3 || segments[0] != 0 || segments[1] != 1 || segments[2] != 2 {
		t.Fatalf("segments = %v", segments)
	}
	if out.(map[string]any)["state"] != "succeeded" || out.(map[string]any)["size"] != float64(10) || out.(map[string]any)["mediaKey"] != "k2" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "twitter.upload_large_media",
		Input: map[string]any{
			"mediaUrl": server.URL + "/media", "mimeType": "video/mp4", "mediaCategory": "tweet_video",
			"totalBytes": float64(1001), "chunkSizeBytes": float64(1),
		},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "twitter.upload_large_media",
		Input: map[string]any{
			"mediaUrl": server.URL + "/media", "mimeType": "video/mp4", "mediaCategory": "tweet_video",
			"totalBytes": float64(12),
		},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	blocking := &twitterExecutor{client: server.Client(), mediaUploadURL: server.URL + "/upload"}
	_, err = blocking.Execute(contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false}), contract.ExecuteRequest{
		ActionID: "twitter.upload_large_media",
		Input: map[string]any{
			"mediaUrl": "http://127.0.0.1:9/video", "mimeType": "video/mp4", "mediaCategory": "tweet_video",
			"totalBytes": float64(10),
		},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
