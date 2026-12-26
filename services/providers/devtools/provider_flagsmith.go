package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const flagsmithBaseURL = "https://edge.api.flagsmith.com/api/v1"

type flagsmithExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFlagsmithExecutor() *flagsmithExecutor {
	return &flagsmithExecutor{client: http.DefaultClient, baseURL: flagsmithBaseURL}
}

func (e *flagsmithExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Flagsmith", providers.APIKeyHeader("X-Environment-Key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "flagsmith.list_flags":
		path = "/flags/"
		flagsmithOptional(query, req.Input, "feature")
	case "flagsmith.get_feature_flag":
		feature, err := providers.ProviderInputString(req.Input, "feature")
		if err != nil {
			return nil, err
		}
		path, query = "/flags/", url.Values{"feature": {feature}}
	case "flagsmith.get_identity_flags":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		path, query = "/identities/", url.Values{"identifier": {identifier}}
	case "flagsmith.identify_identity":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		traits, err := flagsmithTraits(req.Input["traits"])
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/identities/"
		body = map[string]any{"identifier": identifier, "traits": traits}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	headers := map[string]string{"X-Environment-Key": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := flagsmithErrorMessage(payload)
		if message == "" {
			message = "Flagsmith request failed with " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "flagsmith.list_flags":
		items := flagsmithObjectList(payload)
		flags := make([]any, 0, len(items))
		for _, item := range items {
			flags = append(flags, flagsmithNormalizeFlag(item))
		}
		return map[string]any{"flags": flags, "raw": items}, nil
	case "flagsmith.get_feature_flag":
		items := flagsmithObjectList(payload)
		var raw map[string]any
		if len(items) > 0 {
			raw = items[0]
		} else {
			raw = map[string]any{}
		}
		return map[string]any{"flag": flagsmithNormalizeFlag(raw), "raw": raw}, nil
	case "flagsmith.get_identity_flags", "flagsmith.identify_identity":
		raw, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Flagsmith returned a non-object identity response.")
		}
		return map[string]any{"identity": flagsmithNormalizeIdentity(raw), "raw": raw}, nil
	default:
		return payload, nil
	}
}

func flagsmithNormalizeFlag(raw map[string]any) map[string]any {
	flags := make([]any, 0)
	if list, ok := raw["multivariate_feature_state_values"].([]any); ok {
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				flags = append(flags, object)
			}
		}
	}
	out := map[string]any{"raw": raw}
	if feature, ok := raw["feature"].(map[string]any); ok {
		out["feature"] = feature
	}
	if enabled, ok := raw["enabled"].(bool); ok {
		out["enabled"] = enabled
	}
	if value, ok := raw["feature_state_value"]; ok {
		out["feature_state_value"] = value
	}
	if id, ok := raw["featurestate_uuid"].(string); ok {
		out["featurestate_uuid"] = id
	}
	if len(flags) > 0 {
		out["multivariate_feature_state_values"] = flags
	}
	if metadata, ok := raw["metadata"].(map[string]any); ok {
		out["metadata"] = metadata
	}

	return out
}

func flagsmithNormalizeIdentity(raw map[string]any) map[string]any {
	flags := make([]any, 0)
	if list, ok := raw["flags"].([]any); ok {
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				flags = append(flags, flagsmithNormalizeFlag(object))
			}
		}
	}
	traits := make([]any, 0)
	if list, ok := raw["traits"].([]any); ok {
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				trait := map[string]any{"raw": object}
				if key, ok := object["trait_key"].(string); ok {
					trait["trait_key"] = key
				}
				if value, ok := object["trait_value"]; ok {
					trait["trait_value"] = value
				}
				traits = append(traits, trait)
			}
		}
	}
	out := map[string]any{"flags": flags, "traits": traits, "raw": raw}
	if identifier, ok := raw["identifier"].(string); ok {
		out["identifier"] = identifier
	}
	if id, ok := raw["identity_uuid"].(string); ok {
		out["identity_uuid"] = id
	}
	if id, ok := raw["django_id"].(float64); ok {
		out["django_id"] = id
	}

	return out
}

func flagsmithObjectList(payload any) []map[string]any {
	if list, ok := payload.([]any); ok {
		objects := make([]map[string]any, 0, len(list))
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				objects = append(objects, object)
			}
		}
		return objects
	}
	if object, ok := payload.(map[string]any); ok {
		return []map[string]any{object}
	}

	return nil
}

func flagsmithTraits(value any) ([]map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "traits must be an array.")
	}
	traits := make([]map[string]any, 0, len(list))
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "traits items must be objects.")
		}
		key, ok := object["trait_key"].(string)
		if !ok || strings.TrimSpace(key) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "trait_key must be a non-empty string.")
		}
		traits = append(traits, map[string]any{"trait_key": key, "trait_value": object["trait_value"]})
	}

	return traits, nil
}

func flagsmithOptional(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
}

func flagsmithErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "message", "error"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}
	if list, ok := object["errors"].([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		return strings.Join(parts, ", ")
	}

	return ""
}
