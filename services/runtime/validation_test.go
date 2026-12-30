package runtime

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
)

func TestValidateActionInput(t *testing.T) {
	rt := &Runtime{}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"message": map[string]any{"type": "string", "minLength": 1},
		},
		"required": []any{"message"},
	}

	if err := rt.validateActionInput(nil, map[string]any{"anything": true}); err != nil {
		t.Fatalf("empty schema rejected input: %v", err)
	}
	if err := rt.validateActionInput(schema, map[string]any{"message": "hello"}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}

	err := rt.validateActionInput(schema, map[string]any{"message": 123})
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

func TestValidateActionInputSkipsUnsupportedRegexPattern(t *testing.T) {
	rt := &Runtime{}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"domain": map[string]any{"type": "string", "pattern": `^(?!-)[a-z]+$`},
		},
	}
	if err := rt.validateActionInput(schema, map[string]any{"domain": "example"}); err != nil {
		t.Fatalf("JS-only pattern should skip validation, got: %v", err)
	}
}
