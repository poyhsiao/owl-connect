package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKobotoolboxExecutorProjects(t *testing.T) {
	t.Parallel()
	const key = "kobo-secret-789"
	var requests []string
	status := http.StatusOK
	body := `{"count":1,"next":null,"previous":null,"results":[{"uid":"a1","name":"Survey"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKoboToolboxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","baseUrl":"` + server.URL + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.list_assets",
		Credentials: credentials,
		Input:       map[string]any{"query": "Survey", "limit": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_assets: %v", err)
	}
	record := out.(map[string]any)
	if len(record["assets"].([]any)) != 1 || record["count"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /api/v2/assets/?limit=10&q=Survey Token "+key+" " {
		t.Fatalf("list_assets request = %q", requests[0])
	}

	body = `{"uid":"a1","name":"New Survey"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.create_project",
		Credentials: credentials,
		Input:       map[string]any{"name": "New Survey", "sector": "Health"},
	}); err != nil {
		t.Fatalf("create_project: %v", err)
	}
	if !strings.Contains(requests[1], `POST /api/v2/assets/ Token `+key+` {"asset_type":"survey"`) ||
		!strings.Contains(requests[1], `"name":"New Survey"`) {
		t.Fatalf("create_project request = %q", requests[1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.clone_project",
		Credentials: credentials,
		Input:       map[string]any{"sourceAssetUid": "a1", "name": "Copy"},
	}); err != nil {
		t.Fatalf("clone_project: %v", err)
	}
	if !strings.Contains(requests[2], `"clone_from":"a1"`) {
		t.Fatalf("clone_project request = %q", requests[2])
	}

	body = `{"active":true}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kobotoolbox.deploy_project", Credentials: credentials, Input: map[string]any{"assetUid": "a1"},
	}); err != nil {
		t.Fatalf("deploy_project: %v", err)
	}
	if !strings.Contains(requests[3], "POST /api/v2/assets/a1/deployment/") {
		t.Fatalf("deploy_project request = %q", requests[3])
	}

	body = `{"uid":"a1"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kobotoolbox.get_asset", Credentials: credentials, Input: map[string]any{"assetUid": "a1"},
	}); err != nil {
		t.Fatalf("get_asset: %v", err)
	}

	body = `{"count":1,"results":[{"_id":"s1"}]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kobotoolbox.list_submissions", Credentials: credentials, Input: map[string]any{"assetUid": "a1"},
	}); err != nil {
		t.Fatalf("list_submissions: %v", err)
	}

	body = `{"_id":"s1"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.get_submission",
		Credentials: credentials,
		Input:       map[string]any{"assetUid": "a1", "submissionId": "s1"},
	}); err != nil {
		t.Fatalf("get_submission: %v", err)
	}

	body = `{"validation_status":{"uid":"validation_status_approved"}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kobotoolbox.set_submission_validation", Credentials: credentials,
		Input: map[string]any{"assetUid": "a1", "submissionId": "s1", "status": "validation_status_approved"},
	}); err != nil {
		t.Fatalf("set_submission_validation: %v", err)
	}
	if !strings.Contains(requests[7], "PATCH /api/v2/assets/a1/data/s1/validation_status/") ||
		!strings.Contains(requests[7], `"validation_status.uid":"validation_status_approved"`) {
		t.Fatalf("set_submission_validation request = %q", requests[7])
	}

	body = `{"uid":"exp-1"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.start_export",
		Credentials: credentials,
		Input:       map[string]any{"assetUid": "a1", "format": "csv"},
	})
	if err != nil {
		t.Fatalf("start_export: %v", err)
	}
	handle := out.(map[string]any)["exportHandle"].(string)
	if !strings.Contains(handle, "exp-1") {
		t.Fatalf("exportHandle = %q", handle)
	}

	body = `{"status":"complete"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kobotoolbox.get_export", Credentials: credentials, Input: map[string]any{"exportHandle": handle},
	}); err != nil {
		t.Fatalf("get_export: %v", err)
	}
	if !strings.Contains(requests[9], "/api/v2/assets/a1/exports/exp-1/") {
		t.Fatalf("get_export request = %q", requests[9])
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kobotoolbox.delete_submission",
		Credentials: credentials,
		Input:       map[string]any{"assetUid": "a1", "submissionId": "s1"},
	})
	if err != nil {
		t.Fatalf("delete_submission: %v", err)
	}
	if record := out.(map[string]any); record["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kobotoolbox.create_project", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kobotoolbox.list_assets", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kobotoolbox.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kobotoolbox.list_assets", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"detail":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kobotoolbox.list_assets", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
