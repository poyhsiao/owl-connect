package ai

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const reductoAPIBaseURL = "https://platform.reducto.ai"

type reductoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReductoExecutor() *reductoExecutor {
	return &reductoExecutor{client: http.DefaultClient, baseURL: reductoAPIBaseURL}
}

func (e *reductoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Reducto", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var body map[string]any
	switch req.ActionID {
	case "reducto.parse_document":
		path = "/parse"
		body = map[string]any{"input": reductoDocumentURL(input)}
		for inputKey, bodyKey := range map[string]string{"enhance": "enhance", "retrieval": "retrieval", "formatting": "formatting", "spreadsheet": "spreadsheet", "settings": "settings"} {
			if object, ok, err := providers.ProviderObject(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				body[bodyKey] = object
			}
		}
	case "reducto.extract_data":
		path = "/extract"
		instructions := map[string]any{}
		if object, ok, err := providers.ProviderObject(input, "schema"); err != nil {
			return nil, err
		} else if ok {
			instructions["schema"] = object
		} else {
			instructions["schema"] = map[string]any{}
		}
		if value := providers.ProviderOptionalString(input, "systemPrompt"); value != "" {
			instructions["system_prompt"] = value
		}
		body = map[string]any{"input": reductoDocumentURL(input), "instructions": instructions}
		for inputKey, bodyKey := range map[string]string{"parsing": "parsing", "settings": "settings"} {
			if object, ok, err := providers.ProviderObject(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				body[bodyKey] = object
			}
		}
	case "reducto.split_document":
		path = "/split"
		body = map[string]any{
			"input":             reductoDocumentURL(input),
			"split_description": input["splitDescription"],
		}
		if value := providers.ProviderOptionalString(input, "splitRules"); value != "" {
			body["split_rules"] = value
		}
		for inputKey, bodyKey := range map[string]string{"parsing": "parsing", "settings": "settings"} {
			if object, ok, err := providers.ProviderObject(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				body[bodyKey] = object
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Timeout: 120 * time.Second,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(reductoStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Reducto returned an invalid payload.")
	}
	if req.ActionID == "reducto.split_document" {
		result, _ := record["result"].(map[string]any)
		sectionMapping := providers.ProviderNullableObject(result["section_mapping"])
		splits := providers.ProviderNullableArray(result["splits"])
		if splits == nil {
			splits = []any{}
		}
		return map[string]any{
			"sectionMapping": sectionMapping,
			"splits":         splits,
			"usage":          providers.ProviderNullableObject(record["usage"]),
			"result":         providers.ProviderNullableObject(record["result"]),
			"raw":            record,
		}, nil
	}
	return map[string]any{
		"jobId":      providers.ProviderNullableString(record["job_id"]),
		"duration":   providers.ProviderNullableNumber(record["duration"]),
		"pdfUrl":     providers.ProviderNullableString(record["pdf_url"]),
		"studioLink": providers.ProviderNullableString(record["studio_link"]),
		"usage":      providers.ProviderNullableObject(record["usage"]),
		"result":     record["result"],
		"raw":        record,
	}, nil
}

func reductoDocumentURL(input map[string]any) string {
	value, _ := input["documentUrl"].(string)
	return strings.TrimSpace(value)
}

func reductoStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if detail, ok := record["detail"].(string); ok && strings.TrimSpace(detail) != "" {
			message = strings.TrimSpace(detail)
		} else if list, ok := record["detail"].([]any); ok {
			for _, item := range list {
				if entry, ok := item.(map[string]any); ok {
					if text, ok := entry["msg"].(string); ok && strings.TrimSpace(text) != "" {
						message = strings.TrimSpace(text)
						break
					}
				}
			}
		}
		for _, key := range []string{"message", "error", "error_info"} {
			if message != "" {
				break
			}
			message, _ = record[key].(string)
		}
	}
	if message == "" {
		message = "Reducto request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
