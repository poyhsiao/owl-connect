package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dynalistCredentials = `{"apiKey":"dynalist-secret"}`

func newDynalistTestExecutor(t *testing.T, handler http.HandlerFunc) *DynalistExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DynalistExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDynalistActions(t *testing.T) {
	t.Parallel()

	paths := map[string]string{
		"dynalist.list_files": "/file/list", "dynalist.edit_files": "/file/edit",
		"dynalist.read_document": "/doc/read", "dynalist.check_for_updates": "/doc/check_for_updates",
		"dynalist.edit_document": "/doc/edit", "dynalist.add_to_inbox": "/inbox/add",
		"dynalist.get_preference": "/pref/get", "dynalist.set_preference": "/pref/set",
	}

	for action, path := range paths {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			input := map[string]any{"file_id": "f1", "key": "inbox_move_position"}
			executor := newDynalistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode: %v", err)
				}
				if body["token"] != "dynalist-secret" {
					t.Errorf("token = %v", body["token"])
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"_code":"OK","_msg":"ok","files":[]}`))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: dynalistCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out.(map[string]any)["_code"] != "OK" {
				t.Fatalf("out = %#v", out)
			}
		})
	}
}

func TestDynalistValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDynalistTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"_code":"InvalidToken","_msg":"bad dynalist-secret"}`))
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dynalist.list_files", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dynalist.list_files", Credentials: dynalistCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dynalist-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dynalist.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
