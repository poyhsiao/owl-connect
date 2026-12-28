package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mymindTestCredentials = `{"keyId":"test-key-id","keySecret":"dGVzdC1rZXktc2VjcmV0"}`

func newMymindTestExecutor(t *testing.T, handler http.HandlerFunc) *mymindExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMymindExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func mymindAssertJWT(t *testing.T, r *http.Request) {
	t.Helper()
	auth := r.Header.Get("authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		t.Errorf("missing bearer authorization: %q", auth)
		return
	}
	parts := strings.Split(strings.TrimPrefix(auth, "Bearer "), ".")
	if len(parts) != 3 {
		t.Errorf("invalid JWT: %q", auth)
		return
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Errorf("invalid JWT header: %v", err)
		return
	}
	var header map[string]string
	if err := json.Unmarshal(headerRaw, &header); err != nil || header["alg"] != "HS256" || header["kid"] != "test-key-id" {
		t.Errorf("unexpected JWT header: %s", headerRaw)
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Errorf("invalid JWT claims: %v", err)
		return
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsRaw, &claims); err != nil || claims["path"] != r.URL.Path || claims["method"] != r.Method {
		t.Errorf("unexpected JWT claims: %s", claimsRaw)
	}
}

func TestMymindActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   string
	}{
		{action: "mymind.search_objects", input: map[string]any{"query": "design"}, method: http.MethodGet, path: "/search"},
		{action: "mymind.list_objects", input: map[string]any{"objectIds": []any{"o1"}}, method: http.MethodGet, path: "/objects"},
		{action: "mymind.get_object", input: map[string]any{"objectId": "o1"}, method: http.MethodGet, path: "/objects/o1"},
		{action: "mymind.get_object_content", input: map[string]any{"objectId": "o1"}, method: http.MethodGet, path: "/objects/o1/content"},
		{action: "mymind.save_url", input: map[string]any{"url": "https://example.com/a"}, method: http.MethodPost, path: "/objects"},
		{action: "mymind.create_note", input: map[string]any{"content": "# Hello"}, method: http.MethodPost, path: "/objects"},
		{action: "mymind.update_object", input: map[string]any{"objectId": "o1", "title": "New"}, method: http.MethodPatch, path: "/objects/o1"},
		{action: "mymind.update_object_content", input: map[string]any{"objectId": "o1", "content": "# Body"}, method: http.MethodPut, path: "/objects/o1/content", body: "# Body"},
		{action: "mymind.delete_object", input: map[string]any{"objectId": "o1"}, method: http.MethodDelete, path: "/objects/o1"},
		{action: "mymind.restore_object", input: map[string]any{"objectId": "o1"}, method: http.MethodPost, path: "/objects/o1/restore"},
		{action: "mymind.pin_object", input: map[string]any{"objectId": "o1", "position": 1}, method: http.MethodPost, path: "/objects/o1/pin"},
		{action: "mymind.unpin_object", input: map[string]any{"objectId": "o1"}, method: http.MethodDelete, path: "/objects/o1/pin"},
		{action: "mymind.create_object_note", input: map[string]any{"objectId": "o1", "content": "note"}, method: http.MethodPost, path: "/objects/o1/notes", body: "note"},
		{action: "mymind.update_object_note", input: map[string]any{"objectId": "o1", "noteId": "n1", "content": "note"}, method: http.MethodPut, path: "/objects/o1/notes/n1", body: "note"},
		{action: "mymind.delete_object_note", input: map[string]any{"objectId": "o1", "noteId": "n1"}, method: http.MethodDelete, path: "/objects/o1/notes/n1"},
		{action: "mymind.list_tags", input: map[string]any{}, method: http.MethodGet, path: "/tags"},
		{action: "mymind.add_object_tags", input: map[string]any{"objectId": "o1", "tags": []any{"work"}}, method: http.MethodPost, path: "/objects/o1/tags"},
		{action: "mymind.remove_object_tags", input: map[string]any{"objectId": "o1", "tags": []any{"work"}}, method: http.MethodDelete, path: "/objects/o1/tags"},
		{action: "mymind.list_spaces", input: map[string]any{}, method: http.MethodGet, path: "/spaces"},
		{action: "mymind.get_space", input: map[string]any{"spaceId": "s1"}, method: http.MethodGet, path: "/spaces/s1"},
		{action: "mymind.create_space", input: map[string]any{"name": "Reading"}, method: http.MethodPost, path: "/spaces"},
		{action: "mymind.update_space", input: map[string]any{"spaceId": "s1", "name": "New"}, method: http.MethodPatch, path: "/spaces/s1"},
		{action: "mymind.delete_space", input: map[string]any{"spaceId": "s1"}, method: http.MethodDelete, path: "/spaces/s1"},
		{action: "mymind.add_object_to_space", input: map[string]any{"spaceId": "s1", "objectId": "o1"}, method: http.MethodPut, path: "/spaces/s1/objects/o1"},
		{action: "mymind.remove_object_from_space", input: map[string]any{"spaceId": "s1", "objectId": "o1"}, method: http.MethodDelete, path: "/spaces/s1/objects/o1"},
		{action: "mymind.list_links", input: map[string]any{}, method: http.MethodGet, path: "/links"},
		{action: "mymind.create_link", input: map[string]any{"sourceId": "o1", "targetId": "o2"}, method: http.MethodPost, path: "/links"},
		{action: "mymind.delete_link", input: map[string]any{"linkId": "l1"}, method: http.MethodDelete, path: "/links/l1"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newMymindTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				mymindAssertJWT(t, r)
				if tc.action == "mymind.search_objects" && r.URL.Path == "/objects" {
					w.Header().Set("content-type", "application/json")
					_, _ = w.Write([]byte(`[{"id":"o1","title":"Design"}]`))
					return
				}
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("unexpected request: %s %s (want %s %s)", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if tc.body != "" {
					raw := make([]byte, len(tc.body))
					_, _ = r.Body.Read(raw)
					if string(raw) != tc.body || r.Header.Get("content-type") != mymindMarkdown {
						t.Errorf("unexpected markdown body %q content-type %q", raw, r.Header.Get("content-type"))
					}
				}
				w.Header().Set("content-type", "application/json")
				switch tc.action {
				case "mymind.search_objects":
					_, _ = w.Write([]byte(`{"matches":[{"id":"o1","score":0.9}]}`))
				case "mymind.get_object_content":
					w.Header().Set("content-type", mymindMarkdown)
					_, _ = w.Write([]byte("# Object"))
				case "mymind.create_object_note":
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"n1"}`))
				case "mymind.save_url", "mymind.create_note", "mymind.create_link":
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"o1"}`))
				default:
					if strings.HasPrefix(tc.action, "mymind.list_") {
						_, _ = w.Write([]byte(`[{"id":"o1"}]`))
						return
					}
					_, _ = w.Write([]byte(`{"id":"o1","name":"Reading"}`))
				}
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: mymindTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			switch tc.action {
			case "mymind.search_objects":
				matches, ok := record["matches"].([]map[string]any)
				if !ok || len(matches) != 1 || matches[0]["object"] == nil {
					t.Fatalf("search result = %#v", result)
				}
			case "mymind.get_object_content":
				if record["markdown"] != "# Object" || record["hasContent"] != true {
					t.Fatalf("content result = %#v", result)
				}
			case "mymind.create_object_note":
				if record["noteId"] != "n1" {
					t.Fatalf("note result = %#v", result)
				}
			case "mymind.save_url", "mymind.create_note", "mymind.create_link":
				if record["created"] != true {
					t.Fatalf("created result = %#v", result)
				}
			}
		})
	}
}

func TestMymindValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newMymindTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"id":"o1"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.list_tags", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.list_tags", Credentials: `{"keyId":"a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.list_tags", Credentials: `{"keyId":"a","keySecret":"!!!"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.get_object", Credentials: mymindTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.save_url", Credentials: mymindTestCredentials, Input: map[string]any{"url": "javascript:alert(1)"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.unknown", Credentials: mymindTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	noContent := newMymindTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"detail":"Object does not have content"}`))
	})
	result, err := noContent.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mymind.get_object_content", Credentials: mymindTestCredentials, Input: map[string]any{"objectId": "o1"},
	})
	if err != nil {
		t.Fatalf("get_object_content(no content): %v", err)
	}
	if record, ok := result.(map[string]any); !ok || record["hasContent"] != false || record["markdown"] != "" {
		t.Fatalf("result = %#v", result)
	}

	limited := newMymindTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/problem+json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"dGVzdC1rZXktc2VjcmV0 quota exceeded"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.list_tags", Credentials: mymindTestCredentials})
	if err == nil || strings.Contains(err.Error(), "dGVzdC1rZXktc2VjcmV0") {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newMymindTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/problem+json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad gateway"}]}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mymind.list_tags", Credentials: mymindTestCredentials})
	if err == nil || !strings.Contains(err.Error(), "bad gateway") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
