package catalog

import (
	"encoding/json"
	"regexp"

	"github.com/google/jsonschema-go/jsonschema"
)

// actionInputContracts caches compiled, compatibility-filtered input
// contracts by action id. Catalog owns Action input validity so runtime
// dispatch does not maintain a parallel schema cache.
func (c *Catalog) ActionInputContract(actionID string) (*jsonschema.Resolved, error) {
	action, _, ok := c.Action(actionID)
	if !ok || len(action.InputSchema) == 0 {
		return nil, nil
	}
	if cached, ok := c.inputContracts.Load(actionID); ok {
		return cached.(*jsonschema.Resolved), nil
	}
	resolved, err := CompileActionInputSchema(action.InputSchema)
	if err != nil {
		return nil, err
	}
	actual, _ := c.inputContracts.LoadOrStore(actionID, resolved)

	return actual.(*jsonschema.Resolved), nil
}

// CompileActionInputSchema resolves one action's input schema, dropping only
// regex keywords RE2 cannot compile so the remaining constraints still apply.
func CompileActionInputSchema(schema map[string]any) (*jsonschema.Resolved, error) {
	encoded, err := json.Marshal(supportedSchema(schema))
	if err != nil {
		return nil, err
	}
	var parsed jsonschema.Schema
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, err
	}

	return parsed.Resolve(nil)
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
