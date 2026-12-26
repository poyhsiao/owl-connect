package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloudinaryTestCredentials = `{"apiKey":"key","apiSecret":"secret","cloudName":"demo"}`

const cloudinaryTestAsset = `{"asset_id":"a1","public_id":"p1","resource_type":"image","type":"upload","created_at":"2026-01-01","version":2,"tags":["x"],"context":{"k":"v"},"bytes":10,"url":"http://cdn/a.jpg","secure_url":"https://cdn/a.jpg"}`

func cloudinaryTestExecutor(t *testing.T, handler http.HandlerFunc) *cloudinaryExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &cloudinaryExecutor{client: server.Client(), baseURL: server.URL + "/v1_1", AllowPrivateNetwork: true}
}

func cloudinaryExecute(executor *cloudinaryExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCloudinaryRequests(t *testing.T) {
	t.Parallel()
	var method, path, query string
	var form map[string][]string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		if user, pass, ok := r.BasicAuth(); !ok || user != "key" || pass != "secret" {
			t.Errorf("basic auth = %q %q %v", user, pass, ok)
		}
		form = nil
		if r.Method == http.MethodPost {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
			}
			form = r.MultipartForm.Value
		}
		if path == "/v1_1/demo/resources/image/upload" {
			_, _ = w.Write([]byte(`{"resources":[` + cloudinaryTestAsset + `],"next_cursor":"abc"}`))
			return
		}
		_, _ = w.Write([]byte(cloudinaryTestAsset))
	})
	executor := &cloudinaryExecutor{client: server.Client(), baseURL: server.URL + "/v1_1", AllowPrivateNetwork: true}

	out, err := cloudinaryExecute(executor, "cloudinary.upload_asset", map[string]any{
		"fileDataUri": "  data:text/plain;base64,aGk=  ", "publicId": "p1", "tags": []any{"a", "b"},
	}, cloudinaryTestCredentials)
	if err != nil || path != "/v1_1/demo/image/upload" || form["file"][0] != "data:text/plain;base64,aGk=" || form["tags"][0] != "a,b" {
		t.Fatalf("upload: %v %s %v", err, path, form)
	}
	if out.(map[string]any)["asset"].(map[string]any)["assetId"] != "a1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err = cloudinaryExecute(executor, "cloudinary.update_asset", map[string]any{"publicId": "p1", "displayName": "Nice", "resourceType": "video"}, cloudinaryTestCredentials); err != nil {
		t.Fatalf("update: %v", err)
	}
	if path != "/v1_1/demo/video/explicit" || form["public_id"][0] != "p1" || form["display_name"][0] != "Nice" {
		t.Fatalf("path = %s form = %v", path, form)
	}

	if _, err = cloudinaryExecute(executor, "cloudinary.rename_asset", map[string]any{"fromPublicId": "p1", "toPublicId": "p2"}, cloudinaryTestCredentials); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if path != "/v1_1/demo/image/rename" || form["from_public_id"][0] != "p1" || form["to_public_id"][0] != "p2" {
		t.Fatalf("path = %s form = %v", path, form)
	}

	out, err = cloudinaryExecute(executor, "cloudinary.list_assets", map[string]any{"prefix": "p", "maxResults": 5, "includeTags": true}, cloudinaryTestCredentials)
	if err != nil || query != "max_results=5&prefix=p&tags=true" {
		t.Fatalf("list: %v %s", err, query)
	}
	if out.(map[string]any)["nextCursor"] != "abc" || len(out.(map[string]any)["assets"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	if _, err = cloudinaryExecute(executor, "cloudinary.get_asset", map[string]any{"assetId": "a 1"}, cloudinaryTestCredentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	if method != http.MethodGet || path != "/v1_1/demo/resources/a 1" {
		t.Fatalf("request = %s %s", method, path)
	}
}

func TestCloudinaryInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &cloudinaryExecutor{client: http.DefaultClient, baseURL: cloudinaryBaseURL, AllowPrivateNetwork: true}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "no upload source", action: "cloudinary.upload_asset", input: map[string]any{}},
		{name: "two upload sources", action: "cloudinary.upload_asset", input: map[string]any{"fileUrl": "https://example.com/a", "fileDataUri": "data:x"}},
		{name: "http url as data uri", action: "cloudinary.upload_asset", input: map[string]any{"fileDataUri": "https://example.com/a.jpg"}},
		{name: "data uri without base64", action: "cloudinary.upload_asset", input: map[string]any{"fileDataUri": "data:text/plain,hello"}},
		{name: "malformed base64 data uri", action: "cloudinary.upload_asset", input: map[string]any{"fileDataUri": "data:text/plain;base64,!!!"}},
		{name: "empty base64 data uri", action: "cloudinary.upload_asset", input: map[string]any{"fileDataUri": "data:text/plain;base64,"}},
		{name: "bad resource type", action: "cloudinary.list_assets", input: map[string]any{"resourceType": "audio"}},
		{name: "no update fields", action: "cloudinary.update_asset", input: map[string]any{"publicId": "p1"}},
		{name: "missing public id", action: "cloudinary.update_asset", input: map[string]any{"tags": []any{"a"}}},
		{name: "missing rename target", action: "cloudinary.rename_asset", input: map[string]any{"fromPublicId": "p1"}},
		{name: "missing asset id", action: "cloudinary.get_asset", input: map[string]any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cloudinaryExecute(executor, tc.action, tc.input, cloudinaryTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestCloudinaryUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := cloudinaryTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	})
	_, err := cloudinaryExecute(executor, "cloudinary.get_asset", map[string]any{"assetId": "a1"}, cloudinaryTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	limited := cloudinaryTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err = cloudinaryExecute(limited, "cloudinary.get_asset", map[string]any{"assetId": "a1"}, cloudinaryTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	invalid := cloudinaryTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"public_id":"p1"}`))
	})
	_, err = cloudinaryExecute(invalid, "cloudinary.get_asset", map[string]any{"assetId": "a1"}, cloudinaryTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCloudinaryCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &cloudinaryExecutor{client: http.DefaultClient, baseURL: cloudinaryBaseURL}

	for _, credentials := range []string{
		"",
		`{"apiSecret":"secret","cloudName":"demo"}`,
		`{"apiKey":"key","cloudName":"demo"}`,
		`{"apiKey":"key","apiSecret":"secret"}`,
		`not-json`,
	} {
		_, err := cloudinaryExecute(executor, "cloudinary.get_asset", map[string]any{"assetId": "a1"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
