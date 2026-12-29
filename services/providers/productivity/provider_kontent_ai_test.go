package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKontentAIExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, authorization, continuation string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-continuation")}
		w.Header().Set("content-type", "application/json")
		w.Header().Set("x-continuation", "next-token")
		switch {
		case r.URL.Path == "/projects/env-1/items":
			_, _ = io.WriteString(w, `{"items":[{"id":"i1","name":"Hello","codename":"hello"}]}`)
		case r.URL.Path == "/projects/env-1/items/codename/hello":
			_, _ = io.WriteString(w, `{"id":"i1","name":"Hello","codename":"hello","external_id":"ext1"}`)
		case r.URL.Path == "/projects/env-1/types":
			_, _ = io.WriteString(w, `{"types":[{"id":"t1","name":"Article"}]}`)
		case r.URL.Path == "/projects/env-1/types/external-id/ext1":
			_, _ = io.WriteString(w, `{"id":"t1","name":"Article"}`)
		case r.URL.Path == "/projects/env-1/languages":
			_, _ = io.WriteString(w, `{"languages":[{"id":"l1","name":"English","codename":"default","is_active":true,"is_default":true}]}`)
		case r.URL.Path == "/projects/env-1/languages/l1":
			_, _ = io.WriteString(w, `{"id":"l1","name":"English","is_active":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		}
	})
	executor := NewKontentAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"ka-secret","environmentId":"env-1"}`

	for _, tc := range []struct {
		action, method, path, continuation string
		input                              map[string]any
		wantKey                            string
	}{
		{"kontent_ai.list_content_items", http.MethodGet, "/projects/env-1/items", "c-token", map[string]any{"continuationToken": "c-token"}, "items"},
		{"kontent_ai.get_content_item", http.MethodGet, "/projects/env-1/items/codename/hello", "", map[string]any{"identifier": "hello", "identifierType": "codename"}, "item"},
		{"kontent_ai.list_content_types", http.MethodGet, "/projects/env-1/types", "", nil, "types"},
		{"kontent_ai.get_content_type", http.MethodGet, "/projects/env-1/types/external-id/ext1", "", map[string]any{"identifier": "ext1", "identifierType": "externalId"}, "type"},
		{"kontent_ai.list_languages", http.MethodGet, "/projects/env-1/languages", "", nil, "languages"},
		{"kontent_ai.get_language", http.MethodGet, "/projects/env-1/languages/l1", "", map[string]any{"identifier": "l1", "identifierType": "id"}, "language"},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.authorization != "Bearer ka-secret" || last.continuation != tc.continuation {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		payload, ok := out.(map[string]any)
		if !ok || payload[tc.wantKey] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, input := range []map[string]any{
		{"identifier": "x", "identifierType": "invalid"},
		{"identifierType": "id"},
		{},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kontent_ai.get_content_item", Credentials: credentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kontent_ai.list_languages"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kontent_ai.list_languages", Credentials: `{"apiKey":"ka-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kontent_ai.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad ka-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kontent_ai.list_languages", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "ka-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
