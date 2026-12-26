package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLaunchDarklyExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, auth, version, contentType, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("LD-API-Version"), r.Header.Get("Content-Type"), string(raw)}
		w.Header().Set("content-type", "application/json")
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	executor := NewLaunchDarklyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"ld-secret"}`

	for _, tc := range []struct {
		action, method, path, query string
		input                       map[string]any
	}{
		{"launch_darkly.get_caller_identity", http.MethodGet, "/caller-identity", "", nil},
		{"launch_darkly.list_projects", http.MethodGet, "/projects", "limit=10", map[string]any{"limit": float64(10)}},
		{"launch_darkly.get_project", http.MethodGet, "/projects/default", "expand=environments", map[string]any{"projectKey": "default", "expand": "environments"}},
		{"launch_darkly.create_project", http.MethodPost, "/projects", "", map[string]any{"key": "default", "name": "Default"}},
		{"launch_darkly.patch_project", http.MethodPatch, "/projects/default", "", map[string]any{"projectKey": "default", "patch": []any{map[string]any{"op": "replace", "path": "/name", "value": "New"}}}},
		{"launch_darkly.delete_project", http.MethodDelete, "/projects/default", "", map[string]any{"projectKey": "default"}},
		{"launch_darkly.get_environments", http.MethodGet, "/projects/default/environments", "", map[string]any{"projectKey": "default"}},
		{"launch_darkly.get_environment", http.MethodGet, "/projects/default/environments/prod", "", map[string]any{"projectKey": "default", "environmentKey": "prod"}},
		{"launch_darkly.create_environment", http.MethodPost, "/projects/default/environments", "", map[string]any{"projectKey": "default", "key": "prod", "name": "Prod"}},
		{"launch_darkly.patch_environment", http.MethodPatch, "/projects/default/environments/prod", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "patch": []any{map[string]any{"op": "replace"}}}},
		{"launch_darkly.delete_environment", http.MethodDelete, "/projects/default/environments/prod", "", map[string]any{"projectKey": "default", "environmentKey": "prod"}},
		{"launch_darkly.get_feature_flags", http.MethodGet, "/flags/default", "archived=false&summary=true", map[string]any{"projectKey": "default", "archived": false, "summary": true}},
		{"launch_darkly.get_feature_flag", http.MethodGet, "/flags/default/my-flag", "", map[string]any{"projectKey": "default", "featureFlagKey": "my-flag"}},
		{"launch_darkly.create_feature_flag", http.MethodPost, "/flags/default", "", map[string]any{"projectKey": "default", "key": "my-flag", "name": "My Flag", "kind": "boolean"}},
		{"launch_darkly.patch_feature_flag", http.MethodPatch, "/flags/default/my-flag", "dryRun=true", map[string]any{"projectKey": "default", "featureFlagKey": "my-flag", "dryRun": true, "patch": []any{map[string]any{"op": "replace"}}}},
		{"launch_darkly.delete_feature_flag", http.MethodDelete, "/flags/default/my-flag", "", map[string]any{"projectKey": "default", "featureFlagKey": "my-flag"}},
		{"launch_darkly.get_segments", http.MethodGet, "/segments/default/prod", "", map[string]any{"projectKey": "default", "environmentKey": "prod"}},
		{"launch_darkly.get_segment", http.MethodGet, "/segments/default/prod/seg", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "segmentKey": "seg"}},
		{"launch_darkly.create_segment", http.MethodPost, "/segments/default/prod", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "key": "seg", "name": "Seg"}},
		{"launch_darkly.patch_segment", http.MethodPatch, "/segments/default/prod/seg", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "segmentKey": "seg", "patch": []any{map[string]any{"op": "replace"}}}},
		{"launch_darkly.delete_segment", http.MethodDelete, "/segments/default/prod/seg", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "segmentKey": "seg"}},
		{"launch_darkly.search_contexts", http.MethodPost, "/projects/default/environments/prod/contexts/search", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "limit": float64(5)}},
		{"launch_darkly.get_contexts", http.MethodGet, "/projects/default/environments/prod/contexts/user/u1", "limit=5", map[string]any{"projectKey": "default", "environmentKey": "prod", "kind": "user", "key": "u1", "limit": float64(5)}},
		{"launch_darkly.search_context_instances", http.MethodPost, "/projects/default/environments/prod/context-instances/search", "", map[string]any{"projectKey": "default", "environmentKey": "prod"}},
		{"launch_darkly.get_context_instances", http.MethodGet, "/projects/default/environments/prod/context-instances/ci1", "", map[string]any{"projectKey": "default", "environmentKey": "prod", "contextInstanceId": "ci1"}},
		{"launch_darkly.get_members", http.MethodGet, "/members", "limit=20", map[string]any{"limit": float64(20)}},
		{"launch_darkly.get_member", http.MethodGet, "/members/m1", "", map[string]any{"memberId": "m1"}},
		{"launch_darkly.list_teams", http.MethodGet, "/teams", "", nil},
		{"launch_darkly.get_team", http.MethodGet, "/teams/core", "", map[string]any{"teamKey": "core"}},
		{"launch_darkly.create_team", http.MethodPost, "/teams", "", map[string]any{"key": "core", "name": "Core"}},
		{"launch_darkly.patch_team", http.MethodPatch, "/teams/core", "", map[string]any{"teamKey": "core", "instructions": []any{map[string]any{"kind": "addMembersToTeams"}}}},
		{"launch_darkly.delete_team", http.MethodDelete, "/teams/core", "", map[string]any{"teamKey": "core"}},
		{"launch_darkly.add_member_to_teams", http.MethodPatch, "/teams", "", map[string]any{"memberIds": []any{"m1"}, "teamKeys": []any{"core"}}},
		{"launch_darkly.get_tags", http.MethodGet, "/tags", "kind=a&kind=b", map[string]any{"kind": []any{"a", "b"}}},
		{"launch_darkly.get_tokens", http.MethodGet, "/tokens", "showAll=true", map[string]any{"showAll": true}},
		{"launch_darkly.get_token", http.MethodGet, "/tokens/t1", "", map[string]any{"tokenId": "t1"}},
		{"launch_darkly.create_token", http.MethodPost, "/tokens", "", map[string]any{"name": "CI"}},
		{"launch_darkly.patch_token", http.MethodPatch, "/tokens/t1", "", map[string]any{"tokenId": "t1", "patch": []any{map[string]any{"op": "replace"}}}},
		{"launch_darkly.delete_token", http.MethodDelete, "/tokens/t1", "", map[string]any{"tokenId": "t1"}},
		{"launch_darkly.reset_token", http.MethodPost, "/tokens/t1/reset", "expiry=3600", map[string]any{"tokenId": "t1", "expiry": float64(3600)}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.auth != "ld-secret" || last.version != "20240415" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if tc.method == http.MethodGet && out.(map[string]any)["ok"] != true {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "launch_darkly.add_member_to_teams", Credentials: credentials,
		Input: map[string]any{"memberIds": []any{"m1"}, "teamKeys": []any{"core"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if last.contentType != launchDarklyPatch || !strings.Contains(last.body, `"addMembersToTeams"`) {
		t.Fatalf("add_member_to_teams = %q / %q", last.contentType, last.body)
	}

	var body map[string]any
	_ = json.Unmarshal([]byte(last.body), &body)
	instructions := body["instructions"].([]any)[0].(map[string]any)
	if instructions["memberIDs"].([]any)[0] != "m1" {
		t.Fatalf("add_member_to_teams body = %s", last.body)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "launch_darkly.patch_feature_flag", Credentials: credentials,
		Input: map[string]any{"projectKey": "default", "featureFlagKey": "my-flag", "merge": map[string]any{"name": "New"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if last.contentType != launchDarklyMerge || !strings.Contains(last.body, `"New"`) {
		t.Fatalf("merge patch = %q / %q", last.contentType, last.body)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "launch_darkly.patch_feature_flag", Credentials: credentials,
		Input: map[string]any{"projectKey": "default", "featureFlagKey": "my-flag", "instructions": []any{map[string]any{"kind": "turnFlagOn"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if last.contentType != launchDarklyPatch {
		t.Fatalf("semantic patch content-type = %q", last.contentType)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"launch_darkly.get_project", nil},
		{"launch_darkly.create_project", map[string]any{"key": "default"}},
		{"launch_darkly.patch_project", map[string]any{"projectKey": "default"}},
		{"launch_darkly.add_member_to_teams", map[string]any{"memberIds": []any{"m1"}}},
		{"launch_darkly.patch_team", map[string]any{"teamKey": "core"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "launch_darkly.get_caller_identity"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "launch_darkly.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid ld-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "launch_darkly.get_caller_identity", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "ld-secret") {
		t.Fatalf("error leaked secret: %v", err)
	}
}
