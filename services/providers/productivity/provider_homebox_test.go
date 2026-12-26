package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHomeboxActionsAndValidation(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	const secret = "homebox-secret"
	seen := map[string]url.Values{}
	var putBody map[string]any
	var multipartSeen bool
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen[r.Method+" "+r.URL.Path] = r.URL.Query()
		if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			multipartSeen = true
		}
		if r.Method == "PUT" {
			_ = json.NewDecoder(r.Body).Decode(&putBody)
		}
		switch {
		case r.URL.Path == "/api/v1/entities" && r.Method == "GET":
			_, _ = w.Write([]byte(`{"items":[{"id":"e1","name":"Laptop"}],"page":-1,"pageSize":25,"total":1}`))
		case r.URL.Path == "/api/v1/entities/fields":
			_, _ = w.Write([]byte(`["Serial"]`))
		case r.URL.Path == "/api/v1/entities/fields/values":
			_, _ = w.Write([]byte(`["SN-1"]`))
		case strings.HasSuffix(r.URL.Path, "/attachments"):
			_, _ = w.Write([]byte(`{"id":"e1"}`))
		case r.Method == "DELETE":
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/maintenance"), r.URL.Path == "/api/v1/tags", r.URL.Path == "/api/v1/entity-types":
			if r.Method == "GET" {
				_, _ = w.Write([]byte(`[{"id":"t1","name":"Tag"}]`))
			} else {
				_, _ = w.Write([]byte(`{"id":"new-1"}`))
			}
		default:
			_, _ = w.Write([]byte(`{"id":"e1","name":"Laptop","quantity":1}`))
		}
	})
	executor := NewHomeboxExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `","baseUrl":"https://homebox.example.com"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "homebox.list_entities", Credentials: creds,
		Input: map[string]any{"q": "Lap", "tagIds": []any{"t1", "t2"}, "page": 2},
	})
	if err != nil {
		t.Fatalf("list_entities: %v", err)
	}
	if seen["GET /api/v1/entities"].Get("q") != "Lap" || seen["GET /api/v1/entities"]["tags"][0] != "t1" {
		t.Fatalf("query = %v", seen["GET /api/v1/entities"])
	}
	if out.(map[string]any)["page"] != 1 {
		t.Fatalf("page = %#v", out.(map[string]any)["page"])
	}

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"get_status", map[string]any{}},
		{"get_entity", map[string]any{"entityId": "e1"}},
		{"create_entity", map[string]any{"name": "Laptop", "quantity": 1}},
		{"update_entity", map[string]any{"entityId": "e1", "quantity": 3}},
		{"update_entity", map[string]any{"entityId": "e1", "name": " renamed "}},
		{"delete_entity", map[string]any{"entityId": "e1"}},
		{"list_entity_types", map[string]any{}},
		{"create_entity_type", map[string]any{"name": "Device"}},
		{"delete_entity_type", map[string]any{"entityTypeId": "et1"}},
		{"list_tags", map[string]any{}},
		{"create_tag", map[string]any{"name": "Office"}},
		{"delete_tag", map[string]any{"tagId": "t1"}},
		{"get_group_statistics", map[string]any{}},
		{"add_entity_attachment", map[string]any{"entityId": "e1", "file": map[string]any{"contentBase64": base64.StdEncoding.EncodeToString([]byte("hello")), "name": "note.txt"}}},
		{"get_maintenance_log", map[string]any{"entityId": "e1"}},
		{"add_maintenance_entry", map[string]any{"entityId": "e1", "name": "Clean"}},
		{"list_custom_field_names", map[string]any{}},
		{"list_custom_field_values", map[string]any{"field": "Serial"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "homebox." + tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if !multipartSeen {
		t.Fatal("attachment did not send multipart body")
	}
	if putBody["name"] != " renamed " || putBody["assetId"] != "" {
		t.Fatalf("PUT body = %#v", putBody)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_entity", map[string]any{}},
		{"create_entity", map[string]any{}},
		{"add_entity_attachment", map[string]any{"entityId": "e1", "file": map[string]any{}}},
		{"list_custom_field_values", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "homebox." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "homebox.get_status"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "homebox.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHomeboxUpstreamErrorAndRedaction(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	const secret = "homebox-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Bad ` + secret + `"}`))
	})
	executor := NewHomeboxExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "homebox.get_status", Credentials: `{"apiKey":"` + secret + `","baseUrl":"https://homebox.example.com"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
