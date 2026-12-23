package devtools

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const brightDataTestCredentials = `{"apiKey":"test-key"}`

func newBrightDataTestExecutor(t *testing.T, handler http.HandlerFunc) *brightDataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrightDataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBrightDataReadActions(t *testing.T) {
	t.Parallel()

	var path string
	var query url.Values
	var authorization string
	path, query, authorization = "", nil, ""
	executor := newBrightDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, authorization = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/status":
			_, _ = io.WriteString(w, `{"status":"active","customer":"cus_1","can_make_requests":true,"auth_fail_reason":null,"ip":null}`)
		case "/datasets/list":
			_, _ = io.WriteString(w, `[{"id":"gd_one","name":"Set","size":12}]`)
		case "/datasets/views":
			_, _ = io.WriteString(w, `[{"id":"v1","name":"View"}]`)
		case "/datasets/gd_one/metadata":
			_, _ = io.WriteString(w, `{"id":"gd_one","fields":{"title":{"type":"string"}}}`)
		case "/datasets/snapshots/sd_one":
			_, _ = io.WriteString(w, `{"id":"sd_one","status":"ready"}`)
		case "/datasets/snapshots/sd_one/parts":
			_, _ = io.WriteString(w, `{"parts":3}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.get_account_status", Credentials: brightDataTestCredentials})
	if err != nil {
		t.Fatalf("get_account_status: %v", err)
	}
	status := out.(map[string]any)
	if status["status"] != "active" || status["customer"] != "cus_1" || status["canMakeRequests"] != true || status["ip"] != nil {
		t.Fatalf("status = %#v", status)
	}
	if path != "/status" || authorization != "Bearer test-key" {
		t.Fatalf("request = %s %q", path, authorization)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_datasets", Credentials: brightDataTestCredentials})
	if err != nil {
		t.Fatalf("list_datasets: %v", err)
	}
	datasets := out.(map[string]any)["datasets"].([]map[string]any)
	if len(datasets) != 1 || datasets[0]["id"] != "gd_one" || datasets[0]["size"] != int64(12) {
		t.Fatalf("datasets = %#v", datasets)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.get_dataset_metadata", Input: map[string]any{"datasetId": "gd_one"}, Credentials: brightDataTestCredentials})
	if err != nil {
		t.Fatalf("get_dataset_metadata: %v", err)
	}
	if out.(map[string]any)["fields"].(map[string]any)["title"].(map[string]any)["type"] != "string" {
		t.Fatalf("metadata = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_dataset_views", Credentials: brightDataTestCredentials})
	if err != nil {
		t.Fatalf("list_dataset_views: %v", err)
	}
	if views := out.(map[string]any)["views"].([]map[string]any); len(views) != 1 || views[0]["id"] != "v1" {
		t.Fatalf("views = %#v", views)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.get_snapshot_metadata", Input: map[string]any{"snapshotId": "sd_one"}, Credentials: brightDataTestCredentials})
	if err != nil {
		t.Fatalf("get_snapshot_metadata: %v", err)
	}
	if out.(map[string]any)["snapshot"].(map[string]any)["status"] != "ready" {
		t.Fatalf("snapshot = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bright_data.get_snapshot_parts",
		Input:       map[string]any{"snapshotId": "sd_one", "format": "json", "compress": true, "batchSize": float64(1000)},
		Credentials: brightDataTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_snapshot_parts: %v", err)
	}
	if out.(map[string]any)["parts"] != float64(3) {
		t.Fatalf("parts = %#v", out)
	}
	if query.Get("format") != "json" || query.Get("compress") != "true" || query.Get("batch_size") != "1000" {
		t.Fatalf("parts query = %v", query)
	}
}

func TestBrightDataErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrightDataTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"error":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_datasets", Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_datasets", Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"error":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.get_snapshot_metadata", Input: map[string]any{"snapshotId": "sd_one"}, Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not an object`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_datasets", Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.get_dataset_metadata", Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.list_datasets"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bright_data.unknown", Credentials: brightDataTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
