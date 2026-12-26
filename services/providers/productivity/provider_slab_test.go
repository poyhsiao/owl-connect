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

const slabTestCredentials = `{"apiKey":"slab-secret"}`

func newSlabTestExecutor(t *testing.T, handler http.HandlerFunc) *slabExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSlabExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSlabActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	var gotOperations []string
	var gotVariables map[string]any
	executor := newSlabTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		var body struct {
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotOperations = append(gotOperations, body.OperationName)
		gotVariables = body.Variables
		data := map[string]any{}
		switch body.OperationName {
		case "GetOrganization":
			data["organization"] = map[string]any{"id": "org1", "name": "Org"}
		case "ListUsers":
			data["organization"] = map[string]any{"users": []any{map[string]any{"id": "u1"}}}
		case "Search":
			data["search"] = map[string]any{
				"pageInfo": map[string]any{"hasNextPage": false},
				"edges":    []any{map[string]any{"cursor": "c1", "node": map[string]any{"__typename": "PostSearchResult", "title": "Hi", "post": map[string]any{"id": "p1"}}}},
			}
		default:
			for _, spec := range slabSpecs {
				if spec.operation != body.OperationName {
					continue
				}
				if strings.HasSuffix(spec.outKey, "s") {
					data[spec.outKey] = []any{map[string]any{"id": "1"}}
				} else {
					data[spec.outKey] = map[string]any{"id": "1"}
				}
				break
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	})

	for action, operation := range map[string]string{
		"slab.get_organization":       "GetOrganization",
		"slab.list_users":             "ListUsers",
		"slab.get_user":               "GetUser",
		"slab.get_post":               "GetPost",
		"slab.get_posts":              "GetPosts",
		"slab.create_post":            "CreatePost",
		"slab.update_post":            "UpdatePost",
		"slab.sync_post":              "SyncPost",
		"slab.delete_post":            "DeletePost",
		"slab.get_topic":              "GetTopic",
		"slab.get_topics":             "GetTopics",
		"slab.create_topic":           "CreateTopic",
		"slab.update_topic":           "UpdateTopic",
		"slab.delete_topic":           "DeleteTopic",
		"slab.add_topic_to_post":      "AddTopicToPost",
		"slab.remove_topic_from_post": "RemoveTopicFromPost",
		"slab.search":                 "Search",
	} {
		input := map[string]any{}
		switch action {
		case "slab.get_user", "slab.get_post", "slab.update_post", "slab.delete_post", "slab.get_topic", "slab.update_topic", "slab.delete_topic":
			input["id"] = "1"
		case "slab.get_posts", "slab.get_topics":
			input["ids"] = []any{"1", "2"}
		case "slab.sync_post":
			input["externalId"], input["format"], input["content"] = "e1", "markdown", "hello"
		case "slab.create_topic":
			input["name"] = "Topic"
		case "slab.add_topic_to_post", "slab.remove_topic_from_post":
			input["postId"], input["topicId"] = "p1", "t1"
		case "slab.search":
			input["query"] = "hello"
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: slabTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotPath != "/graphql" || gotAuth != "Bearer slab-secret" || gotOperations[0] != operation {
			t.Fatalf("%s path=%s auth=%s op=%v", action, gotPath, gotAuth, gotOperations)
		}
		if out == nil {
			t.Fatalf("%s out=nil", action)
		}
		if action == "slab.search" && out.(map[string]any)["results"].([]any)[0].(map[string]any)["type"] != "POST" {
			t.Fatalf("search out=%#v", out)
		}
		if action == "slab.list_users" && len(out.(map[string]any)["users"].([]any)) != 1 {
			t.Fatalf("list_users out=%#v", out)
		}
		_ = gotVariables
		gotOperations = nil
	}
}

func TestSlabValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSlabTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad slab-secret","extensions":{"code":"UNAUTHENTICATED"}}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slab.get_user", Credentials: slabTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slab.get_posts", Input: map[string]any{"ids": []any{}}, Credentials: slabTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slab.get_organization", Credentials: slabTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "slab-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "slab.get_organization", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slab.unknown", Credentials: slabTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
