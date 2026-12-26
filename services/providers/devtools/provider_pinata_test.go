package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pinataTestCredentials = `{"apiKey":"pinata-secret"}`

func newPinataTestExecutor(t *testing.T, handler http.HandlerFunc) *pinataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPinataExecutor()
	executor.client, executor.baseURL, executor.v3BaseURL = server.Client(), server.URL, server.URL+"/v3"
	return executor
}

func TestPinataActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantAuth   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "pinata.list_files", input: map[string]any{"network": "public", "limit": 5},
			wantPath: "/v3/files/public", wantAuth: "Bearer pinata-secret",
			response: `{"data":{"files":[{"id":"f1","name":"cat.png","cid":"bafy"}],"next_page_token":"n1"}}`,
			check: func(t *testing.T, out any) {
				files := out.(map[string]any)["files"].([]any)
				if len(files) != 1 || files[0].(map[string]any)["id"] != "f1" {
					t.Fatalf("files = %v", files)
				}
				if out.(map[string]any)["nextPageToken"] != "n1" {
					t.Fatalf("nextPageToken = %v", out.(map[string]any)["nextPageToken"])
				}
			},
		},
		{
			action: "pinata.get_file", input: map[string]any{"network": "public", "id": "f1"},
			wantPath: "/v3/files/public/f1",
			response: `{"data":{"id":"f1","name":"cat.png"}}`,
		},
		{
			action: "pinata.update_file", input: map[string]any{"network": "public", "id": "f1", "name": "dog.png"},
			wantMethod: http.MethodPut, wantPath: "/v3/files/public/f1",
			response: `{"data":{"id":"f1","name":"dog.png"}}`,
		},
		{
			action: "pinata.delete_file", input: map[string]any{"network": "public", "id": "f1"},
			wantMethod: http.MethodDelete, wantPath: "/v3/files/public/f1",
			response: `{"ok":true}`,
		},
		{
			action: "pinata.pin_by_cid", input: map[string]any{"cid": "bafy", "groupId": "g1"},
			wantMethod: http.MethodPost, wantPath: "/v3/files/public/pin_by_cid",
			response: `{"data":{"id":"p1","cid":"bafy","status":"queued"}}`,
			check: func(t *testing.T, out any) {
				pin := out.(map[string]any)["pinRequest"].(map[string]any)
				if pin["id"] != "p1" || pin["status"] != "queued" {
					t.Fatalf("pinRequest = %v", pin)
				}
			},
		},
		{
			action: "pinata.query_pin_requests", input: map[string]any{"status": "pinned"},
			wantPath: "/v3/files/public/pin_by_cid?status=pinned",
			response: `{"data":{"jobs":[{"id":"p1","cid":"bafy"}]}}`,
		},
		{
			action: "pinata.list_groups", input: map[string]any{"network": "public"},
			wantPath: "/v3/groups/public",
			response: `{"data":{"groups":[{"id":"g1","name":"Team","is_public":false}]}}`,
			check: func(t *testing.T, out any) {
				groups := out.(map[string]any)["groups"].([]any)
				if len(groups) != 1 || groups[0].(map[string]any)["name"] != "Team" {
					t.Fatalf("groups = %v", groups)
				}
			},
		},
		{
			action: "pinata.get_group", input: map[string]any{"network": "public", "groupId": "g1"},
			wantPath: "/v3/groups/public/g1",
			response: `{"data":{"id":"g1","name":"Team"}}`,
		},
		{
			action: "pinata.create_group", input: map[string]any{"network": "public", "name": "Team"},
			wantMethod: http.MethodPost, wantPath: "/v3/groups/public",
			response: `{"data":{"id":"g1","name":"Team"}}`,
		},
		{
			action: "pinata.update_group", input: map[string]any{"network": "public", "id": "g1", "name": "New"},
			wantMethod: http.MethodPut, wantPath: "/v3/groups/public/g1",
			response: `{"data":{"id":"g1","name":"New"}}`,
		},
		{
			action: "pinata.add_file_to_group", input: map[string]any{"network": "public", "groupId": "g1", "fileId": "f1"},
			wantMethod: http.MethodPut, wantPath: "/v3/groups/public/g1/ids/f1",
			response: `{"ok":true}`,
		},
		{
			action: "pinata.remove_file_from_group", input: map[string]any{"network": "public", "groupId": "g1", "fileId": "f1"},
			wantMethod: http.MethodDelete, wantPath: "/v3/groups/public/g1/ids/f1",
			response: `{"ok":true}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPinataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				wantAuth := tc.wantAuth
				if wantAuth == "" {
					wantAuth = "Bearer pinata-secret"
				}
				if r.Method != method || r.URL.RequestURI() != tc.wantPath || r.Header.Get("authorization") != wantAuth {
					t.Errorf("request = %s %s auth=%q, want %s %s auth=%q", r.Method, r.URL.RequestURI(), r.Header.Get("authorization"), method, tc.wantPath, wantAuth)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pinataTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPinataErrors(t *testing.T) {
	t.Parallel()
	executor := newPinataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"bad pinata-secret"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinata.list_files", Credentials: pinataTestCredentials, Input: map[string]any{"network": "public"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pinata-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pinata.list_files"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinata.list_files", Credentials: pinataTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinata.unknown", Credentials: pinataTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
