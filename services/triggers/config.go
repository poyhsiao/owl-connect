package triggers

import (
	"encoding/json"

	"github.com/google/jsonschema-go/jsonschema"

	"app/services/contract"
)

// applyTriggerConfigDefaults fills catalog defaults for fields the caller
// omitted (or nulled), leaving every supplied value untouched. Reconcile
// uses it instead of strict resolution so stored and executor-visible
// configs carry the catalog defaults (e.g. eventTypes) without rejecting
// shapes earlier trigger batches accepted.
func applyTriggerConfigDefaults(inputs []map[string]any, config map[string]any) map[string]any {
	out := make(map[string]any, len(config))
	for key, value := range config {
		out[key] = value
	}
	for _, input := range inputs {
		handle, _ := input["handle"].(string)
		if handle == "" {
			continue
		}
		defaultValue, hasDefault := input["value"]
		if !hasDefault {
			continue
		}
		if current, supplied := out[handle]; !supplied || current == nil {
			out[handle] = cloneTriggerConfigValue(defaultValue)
		}
	}
	return out
}

func cloneTriggerConfigValue(value any) any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return value
	}
	return out
}

// resolveTriggerConfig resolves defaults and validates a trigger configuration
// against the imported catalog configInputs. Partial mode (options) only
// includes fields with a supplied value or a catalog default.
func resolveTriggerConfig(inputs []map[string]any, config map[string]any, partial bool) (map[string]any, error) {
	if len(inputs) == 0 {
		out := make(map[string]any, len(config))
		for key, value := range config {
			out[key] = value
		}
		return out, nil
	}
	fields := make(map[string]map[string]any, len(inputs))
	for _, input := range inputs {
		handle, _ := input["handle"].(string)
		if handle == "" {
			continue
		}
		fields[handle] = input
	}
	for key := range config {
		if _, ok := fields[key]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unknown Trigger configuration field.")
		}
	}
	out := make(map[string]any, len(fields))
	for handle, field := range fields {
		value, supplied := config[handle]
		defaultValue, hasDefault := field["value"]
		if partial && !supplied && !hasDefault {
			continue
		}
		if !supplied && hasDefault {
			value = defaultValue
			supplied = true
		}
		if value == nil {
			nullable, _ := field["nullable"].(bool)
			if nullable {
				out[handle] = nil
				continue
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger configuration: %s", handle)
		}
		if err := validateTriggerSchema(field["jsonSchema"], value); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger configuration: %s", handle)
		}
		out[handle] = value
	}
	return out, nil
}

func validateTriggerSchema(raw any, value any) error {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(encoded, &schema); err != nil {
		return err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return err
	}
	normalizedRaw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var normalized any
	if err := json.Unmarshal(normalizedRaw, &normalized); err != nil {
		return err
	}
	return resolved.Validate(normalized)
}
