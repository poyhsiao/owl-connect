package knowledge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEnigmaTestExecutor(t *testing.T, handler http.HandlerFunc) *enigmaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEnigmaExecutor()
	executor.graphqlURL = server.URL + "/graphql"
	executor.kybURL = server.URL + "/v2/kyb/"

	return executor
}

func TestEnigmaActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var queries []string
	executor := newEnigmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-api-key")
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		queries = append(queries, body.Query)
		query := body.Query
		data := map[string]any{}
		switch {
		case strings.Contains(query, "GetAccount"):
			data["account"] = map[string]any{"customerId": "c1", "creditsAvailable": 50}
		case strings.Contains(query, "Aggregate"):
			data["aggregate"] = map[string]any{"count": 3}
		case strings.Contains(query, "SearchLists"):
			data["lists"] = map[string]any{"edges": []any{map[string]any{"node": map[string]any{"id": "l1"}}}}
		case strings.Contains(query, "CreateList"):
			data["createList"] = map[string]any{"list": map[string]any{"id": "l2"}}
		case strings.Contains(query, "DeleteList"):
			data["deleteList"] = map[string]any{"id": "l1"}
		case strings.Contains(query, "BackgroundTask"):
			data["backgroundTask"] = map[string]any{"id": "t1"}
		case strings.Contains(query, "ListMaterialization"):
			data["listMaterialization"] = map[string]any{"id": "m1"}
		case strings.Contains(query, "SchemaExtended"):
			data["_schemaExtended"] = map[string]any{"types": []any{map[string]any{"name": "Brand"}}}
		case strings.Contains(query, "CreateSuggestion"):
			data["createSuggestion"] = map[string]any{"suggestion": map[string]any{"id": "s1"}}
		case strings.Contains(query, "Search"):
			data["search"] = []any{map[string]any{"id": "e1", "__typename": "Brand"}}
		}
		encoded, _ := json.Marshal(map[string]any{"data": data, "extensions": map[string]any{}})
		_, _ = w.Write(encoded)
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"enigma.get_account", nil},
		{"enigma.search_graphql", map[string]any{"name": "Acme"}},
		{"enigma.get_business", map[string]any{"id": "e1", "entityType": "BRAND"}},
		{"enigma.get_aggregate_counts", map[string]any{"name": "Acme", "countField": "brand"}},
		{"enigma.search_lists", map[string]any{"name": "lists", "first": 10}},
		{"enigma.create_list", map[string]any{"name": "new", "inputFileUri": "s3://bucket/file"}},
		{"enigma.delete_list", map[string]any{"id": "l1"}},
		{"enigma.get_background_task", map[string]any{"id": "t1"}},
		{"enigma.get_list_materialization", map[string]any{"id": "m1"}},
		{"enigma.get_graphql_schema_extended", nil},
		{"enigma.create_suggestion", map[string]any{"payload": map[string]any{"name": "Acme"}}},
		{"enigma.verify_business_v2", map[string]any{"name": "Acme", "package": "standard"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKey != "s3cr3t-key" || len(queries) != 12 {
		t.Fatalf("apiKey=%q queries=%d", apiKey, len(queries))
	}
}

func TestEnigmaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEnigmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"errors":[{"message":"s3cr3t-key rejected","extensions":{"status":401}}]}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"enigma.search_graphql", nil},
		{"enigma.search_graphql", map[string]any{"id": "e1"}},
		{"enigma.get_business", map[string]any{"id": "e1"}},
		{"enigma.create_list", map[string]any{"name": "new"}},
		{"enigma.delete_list", nil},
		{"enigma.create_suggestion", map[string]any{}},
		{"enigma.verify_business_v2", map[string]any{"name": "a", "names": []any{"a"}}},
		{"enigma.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "enigma.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "enigma.get_account", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "enigma.get_account", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}
