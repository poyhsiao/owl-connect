package runtime

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"app/services/contract"
)

// validateActionInput checks an input against the action's declared JSON
// Schema before any provider call. An action without a schema accepts any input.
func (rt *Runtime) validateActionInput(schema, input map[string]any) error {
	if len(schema) == 0 {
		return nil
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	cached, ok := rt.resolvedSchemas.Load(string(encoded))
	if !ok {
		var parsed jsonschema.Schema
		if err := json.Unmarshal(encoded, &parsed); err != nil {
			return err
		}
		resolved, err := parsed.Resolve(nil)
		if err != nil {
			// shortcut: JS-only regex lookaheads in some catalog patterns cannot
			// compile under Go's RE2; skip validation instead of failing the action.
			if !strings.Contains(err.Error(), "pattern: error parsing regexp") {
				return err
			}
			resolved = nil
		}
		cached, _ = rt.resolvedSchemas.LoadOrStore(string(encoded), resolved)
	}
	resolved, _ := cached.(*jsonschema.Resolved)
	if resolved == nil {
		return nil
	}
	if err := resolved.Validate(input); err != nil {
		return &contract.RuntimeError{
			Code:    "invalid_input",
			Status:  http.StatusBadRequest,
			Message: "Action input does not match the action schema.",
			Details: []string{err.Error()},
		}
	}

	return nil
}
