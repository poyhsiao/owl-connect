package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bitriseTestCredentials = `{"apiKey":"secret"}`

func newBitriseTestExecutor(t *testing.T, handler http.HandlerFunc) *BitriseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &BitriseExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestBitriseReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		query   string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "list apps",
			action:  "bitrise.list_apps",
			input:   map[string]any{"sortBy": "last_build_at", "limit": 10, "title": "My App"},
			path:    "/apps",
			query:   "limit=10&sort_by=last_build_at&title=My+App",
			payload: `{"data":[{"slug":"a1"}],"paging":{"next":"n1","total_item_count":1}}`,
			check: func(t *testing.T, out map[string]any) {
				if apps := out["apps"].([]any); len(apps) != 1 {
					t.Errorf("apps = %#v", apps)
				}
				if paging := out["paging"].(map[string]any); paging["next"] != "n1" {
					t.Errorf("paging = %#v", paging)
				}
			},
		},
		{
			name:    "list apps without paging",
			action:  "bitrise.list_apps",
			path:    "/apps",
			payload: `{"data":[]}`,
			check: func(t *testing.T, out map[string]any) {
				if _, ok := out["paging"]; ok {
					t.Errorf("paging = %#v, want it omitted", out["paging"])
				}
			},
		},
		{
			name:    "list builds",
			action:  "bitrise.list_builds",
			input:   map[string]any{"appSlug": "app 1", "branch": "main", "isPipelineBuild": false, "status": 1},
			path:    "/apps/app 1/builds",
			query:   "branch=main&is_pipeline_build=false&status=1",
			payload: `{"data":[{"slug":"b1"}],"paging":{"page_item_limit":50}}`,
			check: func(t *testing.T, out map[string]any) {
				if builds := out["builds"].([]any); len(builds) != 1 {
					t.Errorf("builds = %#v", builds)
				}
			},
		},
		{
			name:    "get build",
			action:  "bitrise.get_build",
			input:   map[string]any{"appSlug": "app-1", "buildSlug": "build-1"},
			path:    "/apps/app-1/builds/build-1",
			payload: `{"data":{"slug":"build-1","status_text":"success"}}`,
			check: func(t *testing.T, out map[string]any) {
				if build := out["build"].(map[string]any); build["status_text"] != "success" {
					t.Errorf("build = %#v", build)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBitriseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if r.URL.RawQuery != test.query {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, test.query)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: bitriseTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func TestBitriseTriggerBuild(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newBitriseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/apps/app-1/builds" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"status":"ok","build_slug":"b1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bitrise.trigger_build",
		Credentials: bitriseTestCredentials,
		Input: map[string]any{
			"appSlug":             "app-1",
			"branch":              " main ",
			"workflowId":          "wf",
			"pullRequestId":       7,
			"skipGitStatusReport": true,
			"environments":        []any{map[string]any{"key": "FOO", "value": "bar", "isExpand": true}},
		},
	})
	if err != nil {
		t.Fatalf("trigger_build: %v", err)
	}

	hookInfo := request["hook_info"].(map[string]any)
	if hookInfo["type"] != "bitrise" {
		t.Errorf("hook_info = %#v", hookInfo)
	}
	params := request["build_params"].(map[string]any)
	if params["branch"] != "main" || params["workflow_id"] != "wf" || params["pull_request_id"] != float64(7) || params["skip_git_status_report"] != true {
		t.Errorf("build_params = %#v", params)
	}
	environment := params["environments"].([]any)[0].(map[string]any)
	if environment["mapped_to"] != "FOO" || environment["value"] != "bar" || environment["is_expand"] != true {
		t.Errorf("environment = %#v", environment)
	}
	if trigger := out.(map[string]any)["trigger"].(map[string]any); trigger["build_slug"] != "b1" {
		t.Errorf("trigger = %#v", trigger)
	}
}

func TestBitriseInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBitriseTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"bitrise.list_builds", map[string]any{}},
		{"bitrise.get_build", map[string]any{"appSlug": "a"}},
		{"bitrise.trigger_build", map[string]any{"appSlug": "a"}},
		{"bitrise.trigger_build", map[string]any{"appSlug": "a", "branch": "main", "environments": "nope"}},
		{"bitrise.trigger_build", map[string]any{"appSlug": "a", "branch": "main", "environments": []any{map[string]any{"key": "FOO"}}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: bitriseTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBitriseErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"error_msg":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"error":"bad"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"data":"nope"}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newBitriseTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bitrise.list_apps",
				Credentials: bitriseTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestBitriseCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBitriseTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bitrise.list_apps",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBitriseUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newBitriseTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitrise.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
