package productivity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const imgbbCredentials = `{"apiKey":"imgbb-secret"}`

func newImgbbTestExecutor(t *testing.T, handler http.HandlerFunc) *imgbbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewImgbbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestImgbbUploadImage(t *testing.T) {
	t.Parallel()

	var gotQuery, gotContentType, gotForm string
	executor := newImgbbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotContentType = r.URL.RawQuery, r.Header.Get("content-type")
		body, _ := io.ReadAll(r.Body)
		gotForm = string(body)
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"abc","title":"Cat","url_viewer":"https://ibb.co/abc","url":"https://i.ibb.co/abc.png","display_url":"https://i.ibb.co/abc.png","width":100,"height":80,"size":1234,"time":1700000000,"expiration":600,"delete_url":"https://ibb.co/abc/delete","image":{"filename":"abc.png","name":"Cat","mime":"image/png","extension":"png","url":"https://i.ibb.co/abc.png"},"thumb":null,"medium":null}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imgbb.upload_image",
		Input:       map[string]any{"contentBase64": "iVBORw0KGgo=", "name": "Cat", "expiration": float64(600)},
		Credentials: imgbbCredentials,
	})
	if err != nil {
		t.Fatalf("upload_image: %v", err)
	}
	if gotQuery != "key=imgbb-secret" || !strings.HasPrefix(gotContentType, "multipart/form-data;") {
		t.Fatalf("query=%q content-type=%q", gotQuery, gotContentType)
	}
	if !strings.Contains(gotForm, `name="image"`) || !strings.Contains(gotForm, "iVBORw0KGgo=") ||
		!strings.Contains(gotForm, `name="name"`) || !strings.Contains(gotForm, `name="expiration"`) {
		t.Fatalf("form = %q", gotForm)
	}
	upload := out.(map[string]any)["upload"].(map[string]any)
	if upload["id"] != "abc" || upload["imageUrl"] != "https://i.ibb.co/abc.png" || upload["expirationSeconds"] != float64(600) {
		t.Fatalf("upload = %#v", upload)
	}
	if upload["thumb"] != nil || upload["image"].(map[string]any)["mimeType"] != "image/png" {
		t.Fatalf("upload variants = %#v", upload)
	}
}

func TestImgbbInputValidation(t *testing.T) {
	t.Parallel()

	executor := newImgbbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing image", map[string]any{}},
		{"both image sources", map[string]any{"imageUrl": "https://example.com/a.png", "contentBase64": "abc"}},
		{"expiration too low", map[string]any{"contentBase64": "abc", "expiration": float64(59)}},
		{"expiration too high", map[string]any{"contentBase64": "abc", "expiration": float64(15552001)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "imgbb.upload_image", Input: test.input, Credentials: imgbbCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImgbbCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newImgbbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "imgbb.upload_image", Input: map[string]any{"contentBase64": "abc"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow imgbb-secret"}}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad imgbb-secret"}}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad image"}}`, "provider_error", 400},
		{"payload success false", http.StatusOK, `{"success":false,"error":{"message":"bad image"}}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newImgbbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "imgbb.upload_image", Input: map[string]any{"contentBase64": "abc"}, Credentials: imgbbCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "imgbb-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestImgbbUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewImgbbExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "imgbb.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
