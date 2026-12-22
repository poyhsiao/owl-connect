package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCloudflareWorkerActions(t *testing.T) {
	t.Parallel()
	var lastMethod, lastPath, lastQuery string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if r.Header.Get("authorization") != "Bearer cfut_token" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/accounts":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"A","name":"Acme"}],"result_info":{"page":1,"per_page":50,"count":1,"total_count":1,"total_pages":1}}`)
		case r.URL.Path == "/accounts/A/workers/workers" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"w1"}],"result_info":null}`)
		case r.URL.Path == "/accounts/A/workers/workers" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"w2","name":"new"}}`)
		case r.URL.Path == "/accounts/A/workers/workers/w1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"w1","name":"worker"}}`)
		case r.URL.Path == "/accounts/A/workers/workers/w1":
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"w1","name":"updated"}}`)
		case r.URL.Path == "/accounts/A/workers/scripts":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"s1","script_name":"hello"}],"result_info":{"page":1}}`)
		case r.URL.Path == "/accounts/A/workers/scripts-search":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"s2","name":"other"}],"result_info":null}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareWorkerExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"cfut_token","accountId":"A"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_accounts", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if lastPath != "/accounts" || lastQuery != "page=1&per_page=50" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	accounts := out.(map[string]any)["accounts"].([]any)
	if accounts[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("accounts = %#v", accounts)
	}
	info := out.(map[string]any)["resultInfo"].(map[string]any)
	if info["totalCount"] != int64(1) {
		t.Fatalf("resultInfo = %#v", info)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_workers", Input: map[string]any{"page": float64(2)}, Credentials: credentials}); err != nil {
		t.Fatalf("list workers: %v", err)
	}
	if lastQuery != "page=2" {
		t.Fatalf("query = %q", lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.get_worker", Input: map[string]any{"workerId": "w1"}, Credentials: credentials}); err != nil {
		t.Fatalf("get worker: %v", err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.create_worker",
		Input:       map[string]any{"name": "new", "tags": []any{"a", "b"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create worker: %v", err)
	}
	if lastMethod != http.MethodPost || lastBody["name"] != "new" || len(lastBody["tags"].([]any)) != 2 {
		t.Fatalf("request = %s body=%#v", lastMethod, lastBody)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.update_worker",
		Input:       map[string]any{"workerId": "w1", "name": "updated"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update worker: %v", err)
	}
	if lastMethod != http.MethodPut {
		t.Fatalf("method = %s", lastMethod)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.edit_worker", Input: map[string]any{"workerId": "w1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.edit_worker", Input: map[string]any{"workerId": "w1", "logpush": true}, Credentials: credentials}); err != nil {
		t.Fatalf("edit worker: %v", err)
	}
	if lastMethod != http.MethodPatch {
		t.Fatalf("method = %s", lastMethod)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.delete_worker", Input: map[string]any{"workerId": "w1"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete = %#v, %v", out, err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_worker_scripts", Input: map[string]any{}, Credentials: credentials}); err != nil {
		t.Fatalf("list scripts: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.search_worker_scripts", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.search_worker_scripts", Input: map[string]any{"name": "other"}, Credentials: credentials}); err != nil {
		t.Fatalf("search scripts: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_workers", Input: map[string]any{"accountId": "B"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestCloudflareWorkerIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	fallback := false
	tokenStatus := "active"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user/tokens/verify" && fallback {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"not a user token"}]}`)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"denied"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"result":{"id":"t1","status":"`+tokenStatus+`"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareWorkerExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"cfut_token","accountId":"A"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "A" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	fallback = true
	if _, err := executor.QueryIdentity(context.Background(), credentials); err != nil {
		t.Fatalf("fallback identity: %v", err)
	}

	tokenStatus = "disabled"
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	tokenStatus = "active"
	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestCloudflareWorkerScripts(t *testing.T) {
	t.Parallel()
	var metadata map[string]any
	var moduleContent, settingsJSON string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/A/workers/scripts/s1":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
				return
			}
			file, header, err := r.FormFile("main.js")
			if err != nil {
				t.Errorf("main module: %v", err)
				return
			}
			raw, _ := io.ReadAll(file)
			moduleContent = header.Header.Get("Content-Type") + ":" + string(raw)
			metadataRaw, _, _ := r.FormFile("metadata")
			metadataBytes, _ := io.ReadAll(metadataRaw)
			_ = json.Unmarshal(metadataBytes, &metadata)
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"s1","script_name":"hello"}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/A/workers/scripts/s1/content":
			_, _ = io.WriteString(w, `{"success":true,"result":{"id":"s1"}}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/accounts/A/workers/scripts/s1/settings":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
				return
			}
			settingsFile, _, _ := r.FormFile("settings")
			settingsBytes, _ := io.ReadAll(settingsFile)
			settingsJSON = string(settingsBytes)
			_, _ = io.WriteString(w, `{"success":true,"result":{"compatibility_date":"2026-02-01"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/A/workers/scripts/s1/settings":
			_, _ = io.WriteString(w, `{"success":true,"result":{"compatibility_date":"2026-01-01","bindings":[{"name":"X"}],"tags":["a"]}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/A/workers/scripts/s1/content/v2":
			w.Header().Set("content-type", "text/plain")
			_, _ = io.WriteString(w, `export default {}`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/A/workers/scripts/s2/content/v2":
			var buffer bytes.Buffer
			writer := multipart.NewWriter(&buffer)
			metadataPart, _ := writer.CreateFormFile("metadata", "metadata.json")
			_, _ = metadataPart.Write([]byte(`{"main_module":"worker.js"}`))
			modulePart, _ := writer.CreateFormFile("worker.js", "worker.js")
			_, _ = modulePart.Write([]byte(`export default 1`))
			_ = writer.Close()
			w.Header().Set("content-type", writer.FormDataContentType())
			_, _ = w.Write(buffer.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareWorkerExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"cfut_token","accountId":"A"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "cloudflare_worker.upload_worker_script",
		Input: map[string]any{
			"scriptName": "s1", "mainModuleContent": "export default {}",
			"compatibilityDate": "2026-01-01", "bindings": []any{map[string]any{"name": "X"}},
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if metadata["main_module"] != "main.js" || metadata["compatibility_date"] != "2026-01-01" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if moduleContent != "application/javascript+module:export default {}" {
		t.Fatalf("module = %q", moduleContent)
	}
	if out.(map[string]any)["script"].(map[string]any)["name"] != "hello" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.put_worker_script_content",
		Input:       map[string]any{"scriptName": "s1", "content": "export default 1"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("put content: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.get_worker_script_content",
		Input:       map[string]any{"scriptName": "s1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get content: %v", err)
	}
	if out.(map[string]any)["content"] != "export default {}" || out.(map[string]any)["contentType"] != "text/plain" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.get_worker_script_content",
		Input:       map[string]any{"scriptName": "s2"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get multipart content: %v", err)
	}
	if out.(map[string]any)["content"] != "export default 1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.get_worker_script_settings",
		Input:       map[string]any{"scriptName": "s1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	settings := out.(map[string]any)["settings"].(map[string]any)
	if settings["compatibilityDate"] != "2026-01-01" || len(settings["bindings"].([]any)) != 1 || len(settings["tags"].([]any)) != 1 {
		t.Fatalf("settings = %#v", settings)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.patch_worker_script_settings",
		Input:       map[string]any{"scriptName": "s1", "compatibilityDate": "2026-02-01", "logpush": true},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("patch settings: %v", err)
	}
	if !strings.Contains(settingsJSON, `"compatibility_date":"2026-02-01"`) || !strings.Contains(settingsJSON, `"logpush":true`) {
		t.Fatalf("settings json = %q", settingsJSON)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.patch_worker_script_settings",
		Input:       map[string]any{"scriptName": "s1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "cloudflare_worker.upload_worker_script",
		Input:       map[string]any{"scriptName": "s1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestCloudflareWorkerSecretsAndBuilds(t *testing.T) {
	t.Parallel()
	var lastMethod, lastPath string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		switch {
		case r.URL.Path == "/accounts/A/workers/scripts/s1/secrets" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"result":[{"name":"SECRET","type":"secret_text"}],"result_info":{"page":1}}`)
		case r.URL.Path == "/accounts/A/workers/scripts/s1/secrets/SECRET" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"result":{"name":"SECRET","type":"secret_text"}}`)
		case r.URL.Path == "/accounts/A/workers/scripts/s1/secrets" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"success":true,"result":{"name":"SECRET","type":"secret_text"}}`)
		case r.URL.Path == "/accounts/A/workers/scripts/s1/secrets/SECRET" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"success":true,"result":null}`)
		case r.URL.Path == "/accounts/A/workers/scripts/s1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `deleted`)
		case r.URL.Path == "/accounts/A/builds/workers/tag1/triggers":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"trigger_uuid":"t1","trigger_name":"main","branch_includes":["main"]}]}`)
		case r.URL.Path == "/accounts/A/builds/triggers/t1/builds" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"success":true,"result":{"build_uuid":"b1","created_on":"2026-01-01"}}`)
		case r.URL.Path == "/accounts/A/builds/workers/tag1/builds":
			_, _ = io.WriteString(w, `{"success":true,"result":[{"build_uuid":"b1","status":"stopped","build_outcome":"success"}],"result_info":{"page":1}}`)
		case r.URL.Path == "/accounts/A/builds/builds/b1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"result":{"build_uuid":"b1","status":"running"}}`)
		case r.URL.Path == "/accounts/A/builds/builds/b1/logs":
			_, _ = io.WriteString(w, `{"success":true,"result":{"lines":[[1700000000,"building"]],"cursor":"next","truncated":false}}`)
		case r.URL.Path == "/accounts/A/builds/builds/b1/cancel" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"success":true,"result":{"build_uuid":"b1","build_outcome":"cancelled","stopped_on":"2026-01-01"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &cloudflareWorkerExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"cfut_token","accountId":"A"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_worker_script_secrets", Input: map[string]any{"scriptName": "s1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}
	if out.(map[string]any)["resultInfo"].(map[string]any)["page"] != int64(1) {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.get_worker_script_secret", Input: map[string]any{"scriptName": "s1", "secretName": "SECRET"}, Credentials: credentials}); err != nil {
		t.Fatalf("get secret: %v", err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.put_worker_script_secret", Input: map[string]any{"scriptName": "s1", "name": "SECRET", "text": "value"}, Credentials: credentials}); err != nil {
		t.Fatalf("put secret: %v", err)
	}
	if lastBody["type"] != "secret_text" || lastBody["text"] != "value" {
		t.Fatalf("body = %#v", lastBody)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.delete_worker_script_secret", Input: map[string]any{"scriptName": "s1", "secretName": "SECRET"}, Credentials: credentials}); err != nil {
		t.Fatalf("delete secret: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.delete_worker_script", Input: map[string]any{"scriptName": "s1", "force": true}, Credentials: credentials})
	if err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete script = %#v, %v", out, err)
	}
	if lastMethod != http.MethodDelete || lastPath != "/accounts/A/workers/scripts/s1" {
		t.Fatalf("request = %s %s", lastMethod, lastPath)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_build_triggers", Input: map[string]any{"scriptTag": "tag1"}, Credentials: credentials}); err != nil {
		t.Fatalf("list triggers: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.create_manual_build", Input: map[string]any{"triggerUuid": "t1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.create_manual_build", Input: map[string]any{"triggerUuid": "t1", "branch": "main"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["buildUuid"] != "b1" {
		t.Fatalf("create build = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.list_builds", Input: map[string]any{"scriptTag": "tag1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list builds: %v", err)
	}
	if out.(map[string]any)["builds"].([]any)[0].(map[string]any)["state"] != "succeeded" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.get_build", Input: map[string]any{"buildUuid": "b1"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["build"].(map[string]any)["state"] != "running" {
		t.Fatalf("get build = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.get_build_logs", Input: map[string]any{"buildUuid": "b1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	lines := out.(map[string]any)["lines"].([]any)
	if lines[0].(map[string]any)["message"] != "building" || out.(map[string]any)["cursor"] != "next" {
		t.Fatalf("logs = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "cloudflare_worker.cancel_build", Input: map[string]any{"buildUuid": "b1"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["buildOutcome"] != "cancelled" {
		t.Fatalf("cancel = %#v, %v", out, err)
	}
}
