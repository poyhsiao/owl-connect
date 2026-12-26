package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hashnodeTestCredentials = `{"apiKey":"hn_secret"}`

func newHashnodeTestExecutor(t *testing.T, handler http.HandlerFunc) *hashnodeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHashnodeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHashnodeGraphQLActions(t *testing.T) {
	t.Parallel()

	var operations []string
	var bodies []map[string]any
	executor := newHashnodeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer hn_secret" {
			t.Errorf("request = %s %s", r.Method, r.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		operations = append(operations, body["operationName"].(string))
		switch body["operationName"] {
		case "GetCurrentHashnodeUser":
			_, _ = io.WriteString(w, `{"data":{"me":{"id":"u_1","username":"ada","name":"Ada","email":"ada@example.com"}}}`)
		case "ListMyHashnodePublications":
			_, _ = io.WriteString(w, `{"data":{"me":{"publications":{"edges":[{"node":{"id":"p_1","title":"Blog","isTeam":false}}],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}}`)
		case "CreateHashnodeDraft":
			_, _ = io.WriteString(w, `{"data":{"createDraft":{"draft":{"id":"d_1","title":"Hello","updatedAt":"2026-01-01"}}}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"post":{"id":"post_1"}}}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.get_current_user", Credentials: hashnodeTestCredentials,
	})
	if err != nil || out.(map[string]any)["user"].(map[string]any)["username"] != "ada" {
		t.Fatalf("get_current_user = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.list_my_publications", Credentials: hashnodeTestCredentials,
		Input: map[string]any{"first": 5},
	})
	if err != nil || len(out.(map[string]any)["publications"].([]any)) != 1 {
		t.Fatalf("list_my_publications = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.create_draft", Credentials: hashnodeTestCredentials,
		Input: map[string]any{"publicationId": "p_1", "title": "Hello"},
	})
	if err != nil || out.(map[string]any)["draft"].(map[string]any)["id"] != "d_1" {
		t.Fatalf("create_draft = %#v, %v", out, err)
	}
	if len(operations) != 3 || operations[2] != "CreateHashnodeDraft" {
		t.Fatalf("operations = %#v", operations)
	}
	variables := bodies[2]["variables"].(map[string]any)["input"].(map[string]any)
	if variables["publicationId"] != "p_1" || variables["title"] != "Hello" {
		t.Fatalf("variables = %#v", variables)
	}
}

func TestHashnodeErrorsAndValidation(t *testing.T) {
	t.Parallel()

	executor := newHashnodeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":[{"message":"unauthenticated hn_secret","extensions":{"code":"UNAUTHENTICATED"}}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.get_draft", Credentials: hashnodeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hashnode.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.get_current_user", Credentials: hashnodeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hn_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hashnode.unknown", Credentials: hashnodeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
