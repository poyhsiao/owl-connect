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

const docugenerateCredentials = `{"apiKey":"docugen-secret","region":"eu"}`

func newDocugenerateTestExecutor(t *testing.T, handler http.HandlerFunc) *DocugenerateExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocugenerateExecutor{Client: server.Client(), BaseURLByRegion: map[string]string{
		"us": server.URL + "/us", "eu": server.URL + "/eu", "uk": server.URL + "/uk", "au": server.URL + "/au",
	}}
}

func TestDocugenerateActions(t *testing.T) {
	t.Parallel()

	templateJSON := `{"id":"t1","name":"Invoice","created":1700000000,"format":".pdf","page_count":2,"enhanced_syntax":true,"folder":["f1"]}`
	documentJSON := `{"id":"d1","template_id":"t1","created":1700000001,"name":"Inv 1","data_length":3,"document_uri":"https://files/doc.pdf"}`

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "list templates", action: "docugenerate.list_templates",
			input:  map[string]any{"folder": []any{"f1", "f2"}},
			method: http.MethodGet, path: "/eu/template", query: "folder=f1&folder=f2",
			payload: `[` + templateJSON + `]`,
			check: func(t *testing.T, out map[string]any) {
				templates := out["templates"].([]any)
				if len(templates) != 1 || templates[0].(map[string]any)["pageCount"] != float64(2) {
					t.Fatalf("templates = %#v", templates)
				}
			},
		},
		{
			name: "get template", action: "docugenerate.get_template",
			input:  map[string]any{"templateId": "t/1"},
			method: http.MethodGet, path: "/eu/template/t%2F1", payload: templateJSON,
			check: func(t *testing.T, out map[string]any) {
				if tpl := out["template"].(map[string]any); tpl["enhancedSyntax"] != true {
					t.Fatalf("template = %#v", tpl)
				}
			},
		},
		{
			name: "generate document", action: "docugenerate.generate_document",
			input: map[string]any{
				"templateId": "t1", "data": map[string]any{"name": "Acme"}, "name": "Inv 1",
				"outputFormat": ".pdf", "outputQuality": 80, "singleFile": true,
			},
			method:  http.MethodPost,
			path:    "/eu/document",
			body:    `{"template_id":"t1","data":{"name":"Acme"},"name":"Inv 1","output_format":".pdf","output_quality":80,"single_file":true}`,
			payload: documentJSON,
			check: func(t *testing.T, out map[string]any) {
				if doc := out["document"].(map[string]any); doc["documentUrl"] != "https://files/doc.pdf" || doc["dataLength"] != float64(3) {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
		{
			name: "list documents", action: "docugenerate.list_documents",
			input:  map[string]any{"templateId": "t1"},
			method: http.MethodGet, path: "/eu/document", query: "template_id=t1",
			payload: `[` + documentJSON + `]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["documents"].([]any)) != 1 {
					t.Fatalf("documents = %#v", out["documents"])
				}
			},
		},
		{
			name: "get document", action: "docugenerate.get_document",
			input:  map[string]any{"documentId": "d1"},
			method: http.MethodGet, path: "/eu/document/d1", payload: documentJSON,
			check: func(t *testing.T, out map[string]any) {
				if doc := out["document"].(map[string]any); doc["id"] != "d1" {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
		{
			name: "update document", action: "docugenerate.update_document",
			input:  map[string]any{"documentId": "d1", "name": "Renamed"},
			method: http.MethodPut, path: "/eu/document/d1", body: `{"name":"Renamed"}`,
			payload: `{"id":"d1","name":"Renamed"}`,
			check: func(t *testing.T, out map[string]any) {
				if doc := out["document"].(map[string]any); doc["name"] != "Renamed" {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
		{
			name: "delete document", action: "docugenerate.delete_document",
			input:  map[string]any{"documentId": "d1"},
			method: http.MethodDelete, path: "/eu/document/d1",
			check: func(t *testing.T, out map[string]any) {
				if out["deleted"] != true || out["documentId"] != "d1" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocugenerateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "docugen-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: docugenerateCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDocugenerateValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDocugenerateTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow docugen-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"docugenerate.get_template", nil},
		{"docugenerate.generate_document", map[string]any{"templateId": "t1"}},
		{"docugenerate.generate_document", map[string]any{"templateId": "t1", "data": map[string]any{}, "outputFormat": ".exe"}},
		{"docugenerate.generate_document", map[string]any{"templateId": "t1", "data": map[string]any{}, "outputQuality": 101}},
		{"docugenerate.generate_document", map[string]any{"templateId": "t1", "data": map[string]any{}, "singleFile": "yes"}},
		{"docugenerate.list_documents", nil},
		{"docugenerate.update_document", map[string]any{"documentId": "d1"}},
		{"docugenerate.delete_document", nil},
		{"docugenerate.list_templates", map[string]any{"folder": []any{1}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: docugenerateCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`, `{"apiKey":"k","region":"zz"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "docugenerate.list_templates", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docugenerate.list_templates", Credentials: docugenerateCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "docugen-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad docugen-secret"}`))
	})
	errorExecutor := &DocugenerateExecutor{Client: errorServer.Client(), BaseURLByRegion: map[string]string{"us": errorServer.URL}}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docugenerate.list_templates", Credentials: `{"apiKey":"docugen-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "docugen-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "docugenerate.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
