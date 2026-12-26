package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloudconvertTestCredentials = `{"apiKey":"key"}`

func cloudconvertTestExecutor(t *testing.T, handler http.HandlerFunc) *cloudconvertExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &cloudconvertExecutor{
		client:              server.Client(),
		baseURL:             server.URL + "/v2",
		syncBaseURL:         server.URL + "/sync/v2",
		AllowPrivateNetwork: true,
	}
}

func cloudconvertExecute(executor *cloudconvertExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCloudconvertRequests(t *testing.T) {
	t.Parallel()
	var method, path, query string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		body = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch {
		case method == http.MethodGet && path == "/v2/users/me":
			_, _ = w.Write([]byte(`{"data":{"id":"u1","username":"ada"}}`))
		case method == http.MethodGet && path == "/v2/convert/formats":
			_, _ = w.Write([]byte(`{"data":[{"input_format":"pdf"}]}`))
		case method == http.MethodPost && path == "/v2/jobs":
			_, _ = w.Write([]byte(`{"data":{"id":"j1","tasks":[{"operation":"export/url","result":{"files":[{"filename":"out.pdf","url":"https://files.example.com/out.pdf"}]}}]}}`))
		case method == http.MethodGet && path == "/v2/jobs/j1":
			_, _ = w.Write([]byte(`{"data":{"id":"j1","status":"running","tasks":[{"operation":"export/url","result":{"files":[{"url":"https://files.example.com/raw"}]}}]}}`))
		case method == http.MethodGet && path == "/sync/v2/jobs/j1":
			_, _ = w.Write([]byte(`{"data":{"id":"j1","status":"finished","tasks":[{"operation":"export/url","result":{"files":[{"filename":"sync.pdf","url":"https://files.example.com/sync"}]}}]}}`))
		case method == http.MethodGet && path == "/v2/jobs":
			_, _ = w.Write([]byte(`{"data":[{"id":"j1"}],"links":{"next":"x"},"meta":{"total":1}}`))
		case method == http.MethodGet && path == "/v2/tasks/t1":
			_, _ = w.Write([]byte(`{"data":{"id":"t1","status":"running"}}`))
		case method == http.MethodGet && path == "/sync/v2/tasks/t1":
			_, _ = w.Write([]byte(`{"data":{"id":"t1","status":"finished"}}`))
		case method == http.MethodGet && path == "/v2/tasks":
			_, _ = w.Write([]byte(`{"data":[{"id":"t1"}]}`))
		case method == http.MethodPost && path == "/v2/tasks/t1/cancel":
			_, _ = w.Write([]byte(`{"data":{"id":"t1","status":"canceled"}}`))
		case method == http.MethodPost && path == "/v2/tasks/t1/retry":
			_, _ = w.Write([]byte(`{"data":{"id":"t1","status":"waiting"}}`))
		default:
			t.Errorf("request = %s %s", method, path)
		}
	})
	executor := &cloudconvertExecutor{client: server.Client(), baseURL: server.URL + "/v2", syncBaseURL: server.URL + "/sync/v2", AllowPrivateNetwork: true}

	out, err := cloudconvertExecute(executor, "cloudconvert.get_current_user", nil, cloudconvertTestCredentials)
	if err != nil || out.(map[string]any)["user"].(map[string]any)["id"] != "u1" {
		t.Fatalf("current user: %v %#v", err, out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.list_conversion_types", map[string]any{"inputFormat": "pdf", "includeOptions": true}, cloudconvertTestCredentials)
	if err != nil || query != "filter%5Binput_format%5D=pdf&include=options" {
		t.Fatalf("conversion types: %v %s", err, query)
	}
	if len(out.(map[string]any)["conversionTypes"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.create_url_conversion_job", map[string]any{
		"sourceUrl": "http://127.0.0.1/source.pdf", "outputFormat": "docx", "conversionOptions": map[string]any{"quality": 90},
	}, cloudconvertTestCredentials)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	tasks := body["tasks"].(map[string]any)
	convert := tasks["convert-file"].(map[string]any)
	if convert["output_format"] != "docx" || convert["quality"] != float64(90) || tasks["import-source"].(map[string]any)["url"] != "http://127.0.0.1/source.pdf" {
		t.Fatalf("body = %#v", body)
	}
	if len(out.(map[string]any)["files"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.create_url_conversion_job_and_wait", map[string]any{"sourceUrl": "http://127.0.0.1/a", "outputFormat": "pdf"}, cloudconvertTestCredentials)
	if err != nil || path != "/sync/v2/jobs/j1" || query != "include=tasks" {
		t.Fatalf("create and wait: %v %s %s", err, path, query)
	}
	if out.(map[string]any)["job"].(map[string]any)["status"] != "finished" || out.(map[string]any)["files"].([]any)[0].(map[string]any)["filename"] != "sync.pdf" {
		t.Fatalf("out = %#v", out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.get_job", map[string]any{"jobId": "j1"}, cloudconvertTestCredentials)
	if err != nil || path != "/v2/jobs/j1" || query != "include=tasks" {
		t.Fatalf("get job: %v %s %s", err, path, query)
	}
	if out.(map[string]any)["job"].(map[string]any)["status"] != "running" || out.(map[string]any)["files"].([]any)[0].(map[string]any)["filename"] != "raw" {
		t.Fatalf("out = %#v", out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.wait_for_job", map[string]any{"jobId": "j1"}, cloudconvertTestCredentials)
	if err != nil || path != "/sync/v2/jobs/j1" || out.(map[string]any)["job"].(map[string]any)["status"] != "finished" {
		t.Fatalf("wait job: %v %s %#v", err, path, out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.list_jobs", map[string]any{"status": "finished", "page": 2}, cloudconvertTestCredentials)
	if err != nil || query != "filter%5Bstatus%5D=finished&page=2" {
		t.Fatalf("list jobs: %v %s", err, query)
	}
	if out.(map[string]any)["links"].(map[string]any)["next"] != "x" || out.(map[string]any)["meta"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}

	if out, err = cloudconvertExecute(executor, "cloudconvert.delete_job", map[string]any{"jobId": "j1"}, cloudconvertTestCredentials); err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete job: %v %#v", err, out)
	}

	out, err = cloudconvertExecute(executor, "cloudconvert.get_task", map[string]any{"taskId": "t1"}, cloudconvertTestCredentials)
	if err != nil || path != "/v2/tasks/t1" || out.(map[string]any)["task"].(map[string]any)["status"] != "running" {
		t.Fatalf("get task: %v %s %#v", err, path, out)
	}
	out, err = cloudconvertExecute(executor, "cloudconvert.wait_for_task", map[string]any{"taskId": "t1"}, cloudconvertTestCredentials)
	if err != nil || path != "/sync/v2/tasks/t1" || out.(map[string]any)["task"].(map[string]any)["status"] != "finished" {
		t.Fatalf("wait task: %v %s %#v", err, path, out)
	}
	if _, err = cloudconvertExecute(executor, "cloudconvert.list_tasks", map[string]any{"jobId": "j1"}, cloudconvertTestCredentials); err != nil || query != "filter%5Bjob_id%5D=j1" {
		t.Fatalf("list tasks: %v %s", err, query)
	}
	if _, err = cloudconvertExecute(executor, "cloudconvert.cancel_task", map[string]any{"taskId": "t1"}, cloudconvertTestCredentials); err != nil {
		t.Fatalf("cancel task: %v", err)
	}
	if _, err = cloudconvertExecute(executor, "cloudconvert.retry_task", map[string]any{"taskId": "t1"}, cloudconvertTestCredentials); err != nil {
		t.Fatalf("retry task: %v", err)
	}
	if out, err = cloudconvertExecute(executor, "cloudconvert.delete_task", map[string]any{"taskId": "t1"}, cloudconvertTestCredentials); err != nil || out.(map[string]any)["id"] != "t1" {
		t.Fatalf("delete task: %v %#v", err, out)
	}
}

func TestCloudconvertInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &cloudconvertExecutor{client: http.DefaultClient, baseURL: cloudconvertBaseURL, syncBaseURL: cloudconvertSyncBaseURL, AllowPrivateNetwork: true}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing job", action: "cloudconvert.get_job", input: map[string]any{}},
		{name: "missing task", action: "cloudconvert.cancel_task", input: map[string]any{}},
		{name: "zero page", action: "cloudconvert.list_jobs", input: map[string]any{"page": 0}},
		{name: "missing source", action: "cloudconvert.create_url_conversion_job", input: map[string]any{"outputFormat": "pdf"}},
		{name: "missing output format", action: "cloudconvert.create_url_conversion_job", input: map[string]any{"sourceUrl": "https://example.com/a"}},
		{name: "ftp source", action: "cloudconvert.create_url_conversion_job", input: map[string]any{"sourceUrl": "ftp://example.com/a", "outputFormat": "pdf"}},
		{name: "reserved option", action: "cloudconvert.create_url_conversion_job", input: map[string]any{"sourceUrl": "https://example.com/a", "outputFormat": "pdf", "conversionOptions": map[string]any{"operation": "x"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cloudconvertExecute(executor, tc.action, tc.input, cloudconvertTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestCloudconvertUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := cloudconvertTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := cloudconvertExecute(executor, "cloudconvert.get_current_user", nil, cloudconvertTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	limited := cloudconvertTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err = cloudconvertExecute(limited, "cloudconvert.list_jobs", nil, cloudconvertTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	invalid := cloudconvertTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	_, err = cloudconvertExecute(invalid, "cloudconvert.get_current_user", nil, cloudconvertTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCloudconvertCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &cloudconvertExecutor{client: http.DefaultClient, baseURL: cloudconvertBaseURL, syncBaseURL: cloudconvertSyncBaseURL}

	for _, credentials := range []string{"", `{}`, `{"apiKey":""}`, `not-json`} {
		_, err := cloudconvertExecute(executor, "cloudconvert.get_current_user", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
