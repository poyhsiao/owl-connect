package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const agentyTestCredentials = `{"apiKey":"test-key"}`

type agentyUpload struct {
	name string
	body []byte
	mime string
}

func newAgentyTestExecutor(t *testing.T, handler http.HandlerFunc, upload *agentyUpload) *agentyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAgentyExecutor(nil)
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.browserURL = server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.name, upload.body, upload.mime = filename, body, mimeType
			return &models.FileRecord{ID: 7, Filename: filename}, nil
		}
	}

	return executor
}

func TestAgentyGetPageContent(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/content" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agenty-ApiKey") != "test-key" {
			t.Errorf("headers = %v", r.Header)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, "<html>ok</html>")
	}, nil)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.get_page_content",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_page_content: %v", err)
	}
	if body["url"] != "https://example.com" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["content"] != "<html>ok</html>" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentyListAgents(t *testing.T) {
	t.Parallel()

	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/agents" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("limit") != "2" || query.Get("sort") != "name" || query.Get("order") != "desc" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"data":{"result":[{"agent_id":"a1","name":"One"}],"total":3,"limit":2,"offset":0,"returned":1}}`)
	}, nil)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "agenty.list_agents",
		Input: map[string]any{
			"limit": float64(2),
			"sort":  "name",
			"order": "desc",
		},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_agents: %v", err)
	}
	payload := out.(map[string]any)
	if payload["total"] != int64(3) || payload["returned"] != int64(1) {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["agents"].([]any)[0].(map[string]any)["agent_id"] != "a1" {
		t.Fatalf("agents = %#v", payload["agents"])
	}
}

func TestAgentyCreateAndUpdateAgent(t *testing.T) {
	t.Parallel()

	var updateBody map[string]any
	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/agents":
			_, _ = io.WriteString(w, `{"data":{"agent_id":"a1","name":"New"}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/agents/a1":
			_ = json.NewDecoder(r.Body).Decode(&updateBody)
			_, _ = io.WriteString(w, `{"data":{"agent_id":"a1","name":"Updated"}}`)
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
	}, nil)

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.create_agent",
		Input:       map[string]any{"name": "New", "type": "scraping", "config": map[string]any{}},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_agent: %v", err)
	}

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.update_agent",
		Input:       map[string]any{"agent_id": "a1", "name": "Updated"},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("update_agent: %v", err)
	}
	if _, present := updateBody["agent_id"]; present {
		t.Fatalf("update body = %#v", updateBody)
	}
	if out.(map[string]any)["agent"].(map[string]any)["name"] != "Updated" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentyCaptureScreenshot(t *testing.T) {
	t.Parallel()

	png := []byte{0x89, 0x50, 0x4e, 0x47}
	upload := &agentyUpload{}
	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/screenshot" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("content-type", "image/png")
		_, _ = w.Write(png)
	}, upload)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.capture_screenshot",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("capture_screenshot: %v", err)
	}
	if upload.name != "agenty-screenshot.png" || upload.mime != "image/png" || !bytes.Equal(upload.body, png) {
		t.Fatalf("upload = %#v", upload)
	}
	file := out.(map[string]any)["screenshot"].(map[string]any)
	if file["downloadUrl"] != "/v1/files/7" || file["mimetype"] != "image/png" {
		t.Fatalf("file = %#v", file)
	}
}

func TestAgentyDownloadListRows(t *testing.T) {
	t.Parallel()

	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lists/L1/download" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, "id,name\n1,x")
	}, nil)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.download_list_rows",
		Input:       map[string]any{"list_id": "L1"},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("download_list_rows: %v", err)
	}
	if out.(map[string]any)["content"] != "id,name\n1,x" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentyDownloadJobResult(t *testing.T) {
	t.Parallel()

	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jobs/3/export":
			query := r.URL.Query()
			if query.Get("type") != "result" || query.Get("filename") != "output.json" || query.Get("modified") != "1" {
				t.Errorf("query = %v", query)
			}
			_, _ = io.WriteString(w, `{"data":{"downloadlink":"http://`+r.Host+`/export.csv"}}`)
		case "/export.csv":
			_, _ = io.WriteString(w, "a,b")
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}, nil)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.download_job_result",
		Input:       map[string]any{"job_id": float64(3), "format": "JSON", "modified": true},
		Credentials: agentyTestCredentials,
	})
	if err != nil {
		t.Fatalf("download_job_result: %v", err)
	}
	if out.(map[string]any)["content"] != "a,b" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentyInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAgentyTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	}, nil)

	cases := []contract.ExecuteRequest{
		{ActionID: "agenty.get_page_content"},
		{ActionID: "agenty.get_page_content", Input: map[string]any{"url": "ftp://example.com"}},
		{ActionID: "agenty.get_job"},
		{ActionID: "agenty.delete_list_rows", Input: map[string]any{"list_id": "L1", "row_id": []any{}}},
		{ActionID: "agenty.delete_list_rows", Input: map[string]any{"row_id": []any{"r1"}}},
		{ActionID: "agenty.get_agent"},
	}
	for _, req := range cases {
		req.Credentials = agentyTestCredentials
		_, err := executor.Execute(devtoolsAllowPrivateContext(), req)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestAgentyCaptureScreenshotRequiresTransitStorage(t *testing.T) {
	t.Parallel()

	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "image/png")
		_, _ = w.Write([]byte{0x89})
	}, nil)

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "agenty.capture_screenshot",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: agentyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "policy_denied")
}

func TestAgentyErrors(t *testing.T) {
	t.Parallel()

	var status int
	var payload string
	executor := newAgentyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	}, nil)

	status, payload = http.StatusTooManyRequests, `{"error":"slow down"}`
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, payload = http.StatusInternalServerError, `{"message":"boom"}`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `not json`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `{"data":{"result":[],"total":"x","limit":1,"offset":0,"returned":0}}`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.list_agents"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "agenty.unknown", Credentials: agentyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
