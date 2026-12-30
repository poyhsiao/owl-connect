package runtime

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/google/jsonschema-go/jsonschema"

	"app/services/contract"
)

func (rt *Runtime) validateActionInput(schema, input map[string]any) error {
	if len(schema) == 0 {
		return nil
	}
	resolved, err := rt.resolveActionInputSchema(schema)
	if err != nil {
		return err
	}
	if err := resolved.Validate(input); err != nil {
		return &contract.RuntimeError{
			Code:    contract.ErrInvalidInput.Code,
			Status:  http.StatusBadRequest,
			Message: "Action input does not match the action schema.",
			Details: []string{err.Error()},
		}
	}

	return nil
}

func (rt *Runtime) resolveActionInputSchema(schema map[string]any) (*jsonschema.Resolved, error) {
	encoded, err := json.Marshal(supportedSchema(schema))
	if err != nil {
		return nil, err
	}
	cached, ok := rt.resolvedSchemas.Load(string(encoded))
	if !ok {
		var parsed jsonschema.Schema
		if err := json.Unmarshal(encoded, &parsed); err != nil {
			return nil, err
		}
		resolved, err := parsed.Resolve(nil)
		if err != nil {
			return nil, err
		}
		cached, _ = rt.resolvedSchemas.LoadOrStore(string(encoded), resolved)
	}
	return cached.(*jsonschema.Resolved), nil
}

// shortcut: RE2 cannot compile JS lookahead patterns in some catalog schemas,
// drop those pattern keywords until Go validation supports JS regexes.
func supportedSchema(node any) any {
	switch typed := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, value := range typed {
			switch key {
			case "pattern":
				if pattern, ok := value.(string); ok {
					if _, err := regexp.Compile(pattern); err != nil {
						continue
					}
				}
			case "patternProperties":
				if props, ok := value.(map[string]any); ok {
					clean := make(map[string]any, len(props))
					for pattern, subschema := range props {
						if _, err := regexp.Compile(pattern); err != nil {
							continue
						}
						clean[pattern] = supportedSchema(subschema)
					}
					if len(clean) == 0 {
						continue
					}
					out[key] = clean
					continue
				}
			}
			out[key] = supportedSchema(value)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, value := range typed {
			out[i] = supportedSchema(value)
		}
		return out
	default:
		return node
	}
}
