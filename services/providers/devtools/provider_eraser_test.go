package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eraserTestCredentials = `{"apiKey":"secret-eraser-token"}`

func newEraserTestExecutor(t *testing.T, handler http.HandlerFunc) *eraserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEraserExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEraserGenerateDiagramFromDSL(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotBody map[string]any
	var gotAuth string
	executor := newEraserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"diagram":{"id":"d1"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eraser.generate_diagram_from_dsl",
		Input:       map[string]any{"diagramType": "flowchart", "code": "A->B", "title": "Flow"},
		Credentials: eraserTestCredentials,
	})
	if err != nil {
		t.Fatalf("generate_diagram_from_dsl: %v", err)
	}
	if gotPath != "/render/elements" || gotAuth != "Bearer secret-eraser-token" {
		t.Errorf("request = %s auth=%q", gotPath, gotAuth)
	}
	elements, ok := gotBody["elements"].([]any)
	if !ok || len(elements) != 1 {
		t.Fatalf("body = %#v", gotBody)
	}
	if element := elements[0].(map[string]any); element["code"] != "A->B" {
		t.Errorf("elements = %#v", elements)
	}
	if _, ok := out.(map[string]any)["diagram"]; !ok {
		t.Fatalf("output = %#v", out)
	}
}

func TestEraserActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
		resp   string
	}{
		{"eraser.generate_diagram_from_prompt", map[string]any{"text": "draw"}, http.MethodPost, "/render/prompt", nil, map[string]any{"text": "draw"}, `{"ok":true}`},
		{"eraser.list_files", map[string]any{"limit": float64(3)}, http.MethodGet, "/files", url.Values{"limit": {"3"}}, nil, `{"files":[]}`},
		{"eraser.create_file", map[string]any{"title": "T"}, http.MethodPost, "/files", nil, map[string]any{"title": "T"}, `{"id":"f1"}`},
		{"eraser.get_file", map[string]any{"fileId": "f1"}, http.MethodGet, "/files/f1", nil, nil, `{"id":"f1"}`},
		{"eraser.update_file", map[string]any{"fileId": "f1", "title": "T2"}, http.MethodPut, "/files/f1", nil, map[string]any{"title": "T2"}, `{"id":"f1"}`},
		{"eraser.archive_file", map[string]any{"fileId": "f1"}, http.MethodDelete, "/files/f1", nil, nil, `{}`},
		{"eraser.list_diagrams", map[string]any{"fileId": "f1"}, http.MethodGet, "/files/f1/diagrams", nil, nil, `{"diagrams":[]}`},
		{"eraser.create_diagram", map[string]any{"fileId": "f1", "diagramType": "flowchart"}, http.MethodPost, "/files/f1/diagrams", nil, map[string]any{"diagramType": "flowchart"}, `{"id":"d1"}`},
		{"eraser.get_diagram", map[string]any{"fileId": "f1", "diagramId": "d1"}, http.MethodGet, "/files/f1/diagrams/d1", nil, nil, `{"id":"d1"}`},
		{"eraser.update_diagram", map[string]any{"fileId": "f1", "diagramId": "d1", "code": "x"}, http.MethodPut, "/files/f1/diagrams/d1", nil, map[string]any{"code": "x"}, `{"id":"d1"}`},
		{"eraser.delete_diagram", map[string]any{"fileId": "f1", "diagramId": "d1"}, http.MethodDelete, "/files/f1/diagrams/d1", nil, nil, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newEraserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, tc.resp)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: eraserTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if _, skipped := gotBody["fileId"]; skipped {
				t.Errorf("fileId leaked into body: %#v", gotBody)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEraserValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEraserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eraser.generate_diagram_from_dsl", Input: map[string]any{}, Credentials: eraserTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eraser.list_files", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eraser.unknown", Credentials: eraserTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEraserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad token secret-eraser-token"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eraser.list_files", Credentials: eraserTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-eraser-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
