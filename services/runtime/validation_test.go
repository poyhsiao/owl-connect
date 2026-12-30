package runtime

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/catalog"
	"app/services/contract"
)

func testCatalogWithInputSchema(schema map[string]any) *catalog.Catalog {
	return catalog.NewCatalog(&contract.Provider{
		Service: "example",
		Actions: []contract.ActionDefinition{{
			ID:          "example.echo",
			Service:     "example",
			Name:        "echo",
			InputSchema: schema,
		}},
	})
}

func TestValidateActionInput(t *testing.T) {
	rt := &Runtime{Catalog: testCatalogWithInputSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"message": map[string]any{"type": "string", "minLength": 1},
		},
		"required": []any{"message"},
	})}

	if err := rt.validateActionInput("example.echo", map[string]any{"message": "hello"}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}

	err := rt.validateActionInput("example.echo", map[string]any{"message": 123})
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) {
		t.Fatalf("error = %v, want RuntimeError", err)
	}
	if runtimeErr.Code != "invalid_input" || runtimeErr.Status != http.StatusBadRequest {
		t.Fatalf("error = %s/%d, want invalid_input/400", runtimeErr.Code, runtimeErr.Status)
	}
	if !strings.Contains(fmt.Sprint(runtimeErr.Details), "message") {
		t.Fatalf("details = %v, want field name message", runtimeErr.Details)
	}
}

func TestValidateActionInputDropsUnsupportedRegexPatternOnly(t *testing.T) {
	rt := &Runtime{Catalog: testCatalogWithInputSchema(map[string]any{
		"type":     "object",
		"required": []any{"domain"},
		"properties": map[string]any{
			"domain": map[string]any{"type": "string", "pattern": `^(?!-)[a-z]+$`},
		},
	})}
	for _, input := range []map[string]any{{}, {"domain": 123}} {
		if err := rt.validateActionInput("example.echo", input); err == nil {
			t.Fatalf("input %v should fail required/type validation even with JS-only pattern", input)
		}
	}
	if err := rt.validateActionInput("example.echo", map[string]any{"domain": "-bad"}); err != nil {
		t.Fatalf("only the unsupported pattern should be skipped, got: %v", err)
	}
}
