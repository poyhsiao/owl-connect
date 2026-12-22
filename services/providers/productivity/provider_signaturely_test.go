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

const signaturelyTestCredentials = `{"apiKey":"secret"}`

const signaturelyFolderJSON = `{"id":"f1","title":"Folder","parentId":null,"documentsCount":2,"foldersCount":1}`

func newSignaturelyTestExecutor(t *testing.T, handler http.HandlerFunc) *SignaturelyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &SignaturelyExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestSignaturelyActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   map[string]string
		body    map[string]any
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "list folders",
			action:  "signaturely.list_folders",
			input:   map[string]any{"page": 1, "limit": 10, "folderId": "f0", "orderingKey": "title", "orderingDirection": "ASC"},
			method:  http.MethodGet,
			path:    "/api-integrations/folders",
			query:   map[string]string{"page": "1", "limit": "10", "folderId": "f0", "orderingKey": "title", "orderingDirection": "ASC"},
			payload: `{"items":[{"id":"f1","title":"Folder","documentsCount":2,"foldersCount":1}],"itemCount":1,"totalItems":1,"itemsPerPage":10,"totalPages":1,"currentPage":1}`,
			check: func(t *testing.T, out map[string]any) {
				if out["itemCount"] != 1 || len(out["items"].([]any)) != 1 {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "get root folder",
			action:  "signaturely.get_folder",
			input:   map[string]any{"id": nil},
			method:  http.MethodGet,
			path:    "/api-integrations/folders/null",
			payload: signaturelyFolderJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["id"] != "f1" || out["parentId"] != nil {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "create folder",
			action:  "signaturely.create_folder",
			input:   map[string]any{"title": " New ", "parentId": "f0"},
			method:  http.MethodPost,
			path:    "/api-integrations/folders",
			body:    map[string]any{"title": "New", "parentId": "f0"},
			payload: signaturelyFolderJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["documentsCount"] != 2 {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "rename folder",
			action:  "signaturely.rename_folder",
			input:   map[string]any{"id": "f1", "title": "Renamed"},
			method:  http.MethodPatch,
			path:    "/api-integrations/folders/f1",
			body:    map[string]any{"title": "Renamed"},
			payload: signaturelyFolderJSON,
			check:   func(*testing.T, map[string]any) {},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var body map[string]any
			executor := newSignaturelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Api-Key secret" {
					t.Errorf("Authorization = %q", got)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if r.Body != nil {
					raw, _ := io.ReadAll(r.Body)
					_ = json.Unmarshal(raw, &body)
				}
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: signaturelyTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			for key, want := range test.body {
				if body[key] != want {
					t.Errorf("body %s = %#v, want %#v", key, body[key], want)
				}
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func TestSignaturelyInputErrors(t *testing.T) {
	t.Parallel()

	executor := newSignaturelyTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"signaturely.list_folders", map[string]any{"page": 1}},
		{"signaturely.get_folder", map[string]any{}},
		{"signaturely.create_folder", map[string]any{}},
		{"signaturely.rename_folder", map[string]any{"id": "f1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: signaturelyTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestSignaturelyErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"detail":"missing"}`, "provider_error", http.StatusNotFound},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"items":[]}`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"id":"f1","title":"Folder","parentId":"p1","documentsCount":1}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newSignaturelyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			action := "signaturely.list_folders"
			input := map[string]any{"page": 1, "limit": 10}
			if test.payload != `{"items":[]}` && test.status == http.StatusOK {
				action = "signaturely.get_folder"
				input = map[string]any{"id": "f1"}
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Credentials: signaturelyTestCredentials,
				Input:       input,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestSignaturelyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newSignaturelyTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "signaturely.list_folders",
			Credentials: credentials,
			Input:       map[string]any{"page": 1, "limit": 10},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestSignaturelyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newSignaturelyTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "signaturely.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
