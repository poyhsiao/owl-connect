package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const deepgramAPIBaseURL = "https://api.deepgram.com/v1"

type deepgramExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDeepgramExecutor() *deepgramExecutor {
	return &deepgramExecutor{client: http.DefaultClient, baseURL: deepgramAPIBaseURL}
}

var deepgramActionNames = map[string]bool{
	"deepgram.list_projects":         true,
	"deepgram.get_project":           true,
	"deepgram.list_project_keys":     true,
	"deepgram.list_project_balances": true,
	"deepgram.list_models":           true,
	"deepgram.get_model":             true,
	"deepgram.list_project_models":   true,
	"deepgram.get_project_model":     true,
}

func (e *deepgramExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !deepgramActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Deepgram", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	path, query, err := deepgramBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := deepgramErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	record, _ := payload.(map[string]any)
	switch req.ActionID {
	case "deepgram.list_projects":
		items, _ := record["projects"].([]any)
		projects := make([]any, 0, len(items))
		for _, item := range items {
			project := deepgramObject(item)
			projects = append(projects, map[string]any{"project_id": project["project_id"], "name": project["name"]})
		}
		return map[string]any{"projects": projects, "raw": payload}, nil
	case "deepgram.get_project":
		return map[string]any{"project": map[string]any{
			"project_id": deepgramNullable(record["project_id"]), "name": deepgramNullable(record["name"]),
			"mip_opt_out": deepgramNullable(record["mip_opt_out"]),
		}}, nil
	case "deepgram.list_project_keys":
		items, _ := record["api_keys"].([]any)
		keys := make([]any, 0, len(items))
		for _, item := range items {
			entry := deepgramObject(item)
			member := deepgramObject(entry["member"])
			apiKey := deepgramObject(entry["api_key"])
			keys = append(keys, map[string]any{
				"member": map[string]any{"member_id": deepgramNullable(member["member_id"]), "email": deepgramNullable(member["email"])},
				"api_key": map[string]any{
					"api_key_id": deepgramNullable(apiKey["api_key_id"]), "comment": deepgramNullable(apiKey["comment"]),
					"scopes": deepgramStringArray(apiKey["scopes"]), "created": deepgramNullable(apiKey["created"]),
				},
			})
		}
		return map[string]any{"apiKeys": keys, "raw": payload}, nil
	case "deepgram.list_project_balances":
		items, _ := record["balances"].([]any)
		balances := make([]any, 0, len(items))
		for _, item := range items {
			balance := deepgramObject(item)
			balances = append(balances, map[string]any{
				"balance_id": deepgramNullable(balance["balance_id"]), "amount": deepgramNullable(balance["amount"]),
				"units": deepgramNullable(balance["units"]), "purchase_order_id": deepgramNullable(balance["purchase_order_id"]),
			})
		}
		return map[string]any{"balances": balances, "raw": payload}, nil
	case "deepgram.list_models", "deepgram.list_project_models":
		return map[string]any{
			"stt": deepgramModelArray(record["stt"]), "tts": deepgramModelArray(record["tts"]), "raw": payload,
		}, nil
	case "deepgram.get_model", "deepgram.get_project_model":
		return map[string]any{"model": deepgramNormalizeModel(payload)}, nil
	}

	return payload, nil
}

func deepgramBuildRequest(action string, input map[string]any) (string, url.Values, error) {
	projectID := func() (string, error) { return providers.ProviderInputString(input, "projectId") }
	modelID := func() (string, error) { return providers.ProviderInputString(input, "modelId") }
	outdatedQuery := func() url.Values {
		query := url.Values{}
		if outdated, ok := input["includeOutdated"].(bool); ok {
			query.Set("include_outdated", strconv.FormatBool(outdated))
		}
		return query
	}

	switch action {
	case "deepgram.list_projects":
		return "/projects", nil, nil
	case "deepgram.get_project":
		id, err := projectID()
		if err != nil {
			return "", nil, err
		}
		return "/projects/" + providers.JSEncode(id), nil, nil
	case "deepgram.list_project_keys":
		id, err := projectID()
		if err != nil {
			return "", nil, err
		}
		query := url.Values{}
		if status := providers.ProviderOptionalString(input, "status"); status != "" {
			if status != "active" && status != "expired" {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "status must be active or expired.")
			}
			query.Set("status", status)
		}
		return "/projects/" + providers.JSEncode(id) + "/keys", query, nil
	case "deepgram.list_project_balances":
		id, err := projectID()
		if err != nil {
			return "", nil, err
		}
		return "/projects/" + providers.JSEncode(id) + "/balances", nil, nil
	case "deepgram.list_models":
		return "/models", outdatedQuery(), nil
	case "deepgram.get_model":
		id, err := modelID()
		if err != nil {
			return "", nil, err
		}
		return "/models/" + providers.JSEncode(id), nil, nil
	case "deepgram.list_project_models":
		id, err := projectID()
		if err != nil {
			return "", nil, err
		}
		return "/projects/" + providers.JSEncode(id) + "/models", outdatedQuery(), nil
	case "deepgram.get_project_model":
		project, err := projectID()
		if err != nil {
			return "", nil, err
		}
		model, err := modelID()
		if err != nil {
			return "", nil, err
		}
		return "/projects/" + providers.JSEncode(project) + "/models/" + providers.JSEncode(model), nil, nil
	}

	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func deepgramModelArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	flat := make([]any, 0, len(items))
	for _, item := range items {
		if nested, ok := item.([]any); ok {
			for _, child := range nested {
				flat = append(flat, deepgramNormalizeModel(child))
			}
			continue
		}
		flat = append(flat, deepgramNormalizeModel(item))
	}

	return flat
}

func deepgramNormalizeModel(value any) map[string]any {
	record := deepgramObject(value)
	metadata := deepgramObject(record["metadata"])
	var meta any
	if record["metadata"] != nil {
		meta = map[string]any{
			"accent": deepgramNullable(metadata["accent"]), "age": deepgramNullable(metadata["age"]),
			"color": deepgramNullable(metadata["color"]), "display_name": deepgramNullable(metadata["display_name"]),
			"image": deepgramNullable(metadata["image"]), "sample": deepgramNullable(metadata["sample"]),
			"tags": deepgramStringArray(metadata["tags"]), "use_cases": deepgramStringArray(metadata["use_cases"]),
		}
	}

	return map[string]any{
		"name": deepgramNullable(record["name"]), "canonical_name": deepgramNullable(record["canonical_name"]),
		"architecture": deepgramNullable(record["architecture"]), "languages": deepgramStringArray(record["languages"]),
		"version": deepgramNullable(record["version"]), "uuid": deepgramNullable(record["uuid"]),
		"batch": deepgramNullable(record["batch"]), "streaming": deepgramNullable(record["streaming"]),
		"formatted_output": deepgramNullable(record["formatted_output"]), "metadata": meta,
	}
}

func deepgramStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func deepgramObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func deepgramNullable(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func deepgramErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "err_msg", "error", "detail"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return ""
}
