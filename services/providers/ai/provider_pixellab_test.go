package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const pixellabTestCredentials = `{"apiKey":"pixellab-secret"}`

var pixellabTestPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}
var pixellabTestImage = map[string]any{"base64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pixellabTestPNG), "format": "png"}

func newPixellabTestExecutor(t *testing.T, handler http.HandlerFunc) *pixellabExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPixellabExecutor(nil, nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.readTransit = func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
		return &models.FileRecord{ID: 1, Filename: "input.png", Size: int64(len(pixellabTestPNG))}, pixellabTestPNG, nil
	}
	executor.uploadTransit = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 42, Filename: filename, Size: int64(len(body))}, nil
	}
	return executor
}

func TestPixellabActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "pixellab.get_balance", wantPath: "/balance",
			response: `{"credits":{"usd":5},"subscription":{"status":"active","plan":"pro","generations":8,"total":10}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["creditsUsd"] != float64(5) {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action:     "pixellab.start_generate_image",
			input:      map[string]any{"description": "a cat", "imageSize": map[string]any{"width": 64, "height": 64}},
			wantMethod: http.MethodPost, wantPath: "/generate-image-v2",
			response: `{"background_job_id":"job1","status":"processing","usage":{"type":"usd","usd":0.1}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["jobId"] != "job1" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action:     "pixellab.create_pixflux_image",
			input:      map[string]any{"description": "a dog", "imageSize": map[string]any{"width": 64, "height": 64}},
			wantMethod: http.MethodPost, wantPath: "/create-image-pixflux",
			response: `{"image":` + pixellabJSONImage() + `,"usage":{"type":"usd","usd":0.2}}`,
			check: func(t *testing.T, out any) {
				image := out.(map[string]any)["image"].(map[string]any)
				if image["fileId"] != "42" || image["mimeType"] != "image/png" {
					t.Fatalf("image = %v", image)
				}
			},
		},
		{
			action:     "pixellab.start_text_animation",
			input:      map[string]any{"action": "jump", "frameCount": 4, "firstFrame": map[string]any{"fileId": "1"}},
			wantMethod: http.MethodPost, wantPath: "/animate-with-text-v3",
			response: `{"background_job_id":"job2","status":"queued"}`,
		},
		{
			action: "pixellab.get_background_job", input: map[string]any{"jobId": "job2"},
			wantPath: "/background-jobs/job2",
			response: `{"id":"job2","status":"completed","created_at":"2026-01-01","last_response":{"image":` + pixellabJSONImage() + `},"usage":{"type":"generations","generations":1}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["imageCount"] != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pixellab.list_characters", input: map[string]any{"limit": 2},
			wantPath: "/characters?limit=2",
			response: `{"characters":[{"id":"c1","name":"Hero","prompt":"hero","size":{"width":32,"height":32},"directions":4,"created_at":"2026-01-01","animation_count":0,"template_id":"t1"}],"total":1}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["characters"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pixellab.get_character", input: map[string]any{"characterId": "c1"},
			wantPath: "/characters/c1",
			response: `{"id":"c1","name":"Hero","prompt":"hero","size":{"width":32,"height":32},"directions":4,"created_at":"2026-01-01","animation_count":0,"template_id":"t1"}`,
		},
		{
			action:     "pixellab.start_create_character_v3",
			input:      map[string]any{"description": "hero", "imageSize": map[string]any{"width": 32, "height": 32}},
			wantMethod: http.MethodPost, wantPath: "/create-character-v3",
			response: `{"background_job_id":"job3","character_id":"c1","status":"processing"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["characterId"] != "c1" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pixellab.list_objects", wantPath: "/objects",
			response: `{"objects":[{"id":"o1","prompt":"sword","size":{"width":32,"height":32},"directions":8,"created_at":"2026-01-01"}],"total":1}`,
		},
		{
			action:     "pixellab.start_create_object_1_direction",
			input:      map[string]any{"description": "sword"},
			wantMethod: http.MethodPost, wantPath: "/create-1-direction-object",
			response: `{"background_job_id":"job4","object_id":"o1","status":"processing","n_frames":4}`,
		},
		{
			action:     "pixellab.start_create_ui_asset",
			input:      map[string]any{"description": "button"},
			wantMethod: http.MethodPost, wantPath: "/create-ui-asset",
			response: `{"background_job_id":"job5","ui_asset_id":"u1","status":"processing"}`,
		},
		{
			action:     "pixellab.start_inpaint",
			input:      map[string]any{"description": "fix", "imageSize": map[string]any{"width": 32, "height": 32}, "image": map[string]any{"fileId": "1"}, "maskImage": map[string]any{"fileId": "1"}},
			wantMethod: http.MethodPost, wantPath: "/inpaint-v3",
			response: `{"background_job_id":"job6","status":"processing"}`,
		},
		{
			action:     "pixellab.enhance_pixen_prompt",
			input:      map[string]any{"description": "cat", "imageSize": map[string]any{"width": 32, "height": 32}},
			wantMethod: http.MethodPost, wantPath: "/enhance-pixen-prompt",
			response: `{"enhanced_prompt":"a detailed pixel cat"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["enhancedPrompt"] != "a detailed pixel cat" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pixellab.download_character_zip", input: map[string]any{"characterId": "c1"},
			wantPath: "/characters/c1/zip", response: "PK\x03\x04zip-bytes",
			check: func(t *testing.T, out any) {
				file := out.(map[string]any)["file"].(map[string]any)
				if file["fileId"] != "42" || file["name"] != "pixellab-character-c1.zip" {
					t.Fatalf("file = %v", file)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPixellabTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.RequestURI() != tc.wantPath || r.Header.Get("authorization") != "Bearer pixellab-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.RequestURI(), r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pixellabTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func pixellabJSONImage() string {
	return `{"base64":"` + "data:image/png;base64," + base64.StdEncoding.EncodeToString(pixellabTestPNG) + `","format":"png"}`
}

func TestPixellabAllActionsAreSupported(t *testing.T) {
	t.Parallel()
	if len(pixellabRoutes) != 56 {
		t.Fatalf("route count = %d, want 56", len(pixellabRoutes))
	}
	record := map[string]any{
		"id": "c1", "name": "Hero", "prompt": "hero", "size": map[string]any{"width": 32, "height": 32},
		"directions": 4, "created_at": "2026-01-01", "animation_count": 0, "template_id": "t1",
		"background_job_id": "j1", "character_id": "c1", "object_id": "o1", "ui_asset_id": "u1",
		"status": "processing", "n_frames": 4,
		"image": pixellabTestImage, "images": []any{pixellabTestImage}, "keypoints": []any{map[string]any{"x": 1, "y": 2, "label": "NOSE", "z_index": 0}},
		"enhanced_prompt": "enhanced", "credits": map[string]any{"usd": 5},
		"subscription":       map[string]any{"status": "active", "generations": 1, "total": 2},
		"background_job_ids": []any{"j1"}, "animation_group_id": "ag1", "mode": "v3",
		"frame_count": 4, "description": "x", "submissions": []any{map[string]any{"direction": "down", "status": "processing"}},
		"characters": []any{}, "objects": []any{}, "ui_assets": []any{}, "total": 0,
		"tags": []any{"a"}, "created_object_ids": []any{"o2"}, "success": true,
	}
	response, _ := json.Marshal(record)
	executor := newPixellabTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/zip") {
			_, _ = w.Write([]byte("PK\x03\x04"))
			return
		}
		_, _ = w.Write(response)
	})
	for action, route := range pixellabRoutes {
		input := map[string]any{
			"description": "x", "imageSize": map[string]any{"width": 32, "height": 32},
			"action": "x", "characterId": "c1", "objectId": "o1", "uiAssetId": "u1",
			"jobId": "j1", "editDescription": "x", "tags": []any{"a"}, "indices": []any{1},
			"directions": []any{"down"},
		}
		for field, kind := range route.images {
			switch kind {
			case "image", "inpaintImage", "inpaintMask":
				input[field] = map[string]any{"fileId": "1"}
			case "imageList":
				input[field] = []any{map[string]any{"fileId": "1"}}
			case "sizedFlatList", "sizedNestedList", "frameList":
				input[field] = []any{map[string]any{"file": map[string]any{"fileId": "1"}, "width": 32, "height": 32}}
			case "sizedFlat", "sizedNested", "frame":
				input[field] = map[string]any{"file": map[string]any{"fileId": "1"}, "width": 32, "height": 32}
			}
		}
		if action == "pixellab.animate_with_skeleton" {
			input["skeletonKeypoints"] = []any{[]any{map[string]any{"x": 1, "y": 2, "label": "NOSE"}}}
		}
		if action == "pixellab.start_create_object_8_directions" {
			delete(input, "imageSize")
			delete(input, "referenceImage")
			delete(input, "styleImage")
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: pixellabTestCredentials, Input: input,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestPixellabErrors(t *testing.T) {
	t.Parallel()
	executor := newPixellabTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad pixellab-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pixellab.get_balance", Credentials: pixellabTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pixellab-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pixellab.get_balance"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pixellab.start_text_animation", Credentials: pixellabTestCredentials,
		Input: map[string]any{"action": "jump", "frameCount": 3},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pixellab.unknown", Credentials: pixellabTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
