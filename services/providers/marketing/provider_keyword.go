package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	keywordBaseURL   = "https://app.keyword.com"
	keywordAPIPrefix = "/api/v2"
)

// keywordExecutor implements the Keyword.com v2 rank-tracking actions.
type keywordExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKeywordExecutor() *keywordExecutor {
	return &keywordExecutor{client: http.DefaultClient, baseURL: keywordBaseURL}
}

func (e *keywordExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Keyword.com", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "keyword.get_current_user":
		path = "/users/self"
	case "keyword.list_projects":
		path = "/groups/active"
	case "keyword.get_project":
		project, err := providers.ProviderInputString(req.Input, "projectName")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + providers.JSEncode(project)
	case "keyword.list_keywords":
		project, err := providers.ProviderInputString(req.Input, "projectName")
		if err != nil {
			return nil, err
		}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
			}
			query.Set("page", strconv.Itoa(page))
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			if perPage < 1 || perPage > 250 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 250.")
			}
			query.Set("per_page", strconv.Itoa(perPage))
		}
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			query.Set("date", date)
		}
		path = "/groups/" + providers.JSEncode(project) + "/keywords"
	case "keyword.get_keyword":
		project, err := providers.ProviderInputString(req.Input, "projectName")
		if err != nil {
			return nil, err
		}
		keywordID, err := providers.ProviderInputString(req.Input, "keywordId")
		if err != nil {
			return nil, err
		}
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			query.Set("date", date)
		}
		path = "/groups/" + providers.JSEncode(project) + "/keywords/" + providers.JSEncode(keywordID)
	case "keyword.list_project_regions":
		project, err := providers.ProviderInputString(req.Input, "projectName")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + providers.JSEncode(project) + "/regions"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + keywordAPIPrefix + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, keywordStatusError(raw, status, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com response was not an object.")
	}

	switch req.ActionID {
	case "keyword.get_current_user":
		user, err := keywordDataObject(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "keyword.list_projects":
		items, err := keywordDataArray(record)
		if err != nil {
			return nil, err
		}
		projects := make([]any, 0, len(items))
		for _, item := range items {
			resource, err := keywordResource(item)
			if err != nil {
				return nil, err
			}
			projects = append(projects, resource)
		}
		return map[string]any{"projects": projects}, nil
	case "keyword.get_project":
		data, err := keywordDataObject(record)
		if err != nil {
			return nil, err
		}
		project, err := keywordResource(data)
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": project}, nil
	case "keyword.list_keywords":
		items, err := keywordDataArray(record)
		if err != nil {
			return nil, err
		}
		keywords := make([]any, 0, len(items))
		for _, item := range items {
			resource, err := keywordResource(item)
			if err != nil {
				return nil, err
			}
			keywords = append(keywords, resource)
		}
		meta, _ := record["meta"].(map[string]any)
		links, _ := record["links"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		if links == nil {
			links = map[string]any{}
		}
		return map[string]any{"keywords": keywords, "meta": meta, "links": links}, nil
	case "keyword.get_keyword":
		data, err := keywordDataObject(record)
		if err != nil {
			return nil, err
		}
		resource, err := keywordResource(data)
		if err != nil {
			return nil, err
		}
		return map[string]any{"keyword": resource}, nil
	default:
		items, err := keywordDataArray(record)
		if err != nil {
			return nil, err
		}
		regions := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com region item was invalid.")
			}
			region, _ := object["region"].(string)
			if region == "" {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com region item is missing region.")
			}
			lang, _ := object["lang"].(string)
			kind, _ := object["type"].(string)
			total, _ := object["total"].(float64)
			regions = append(regions, map[string]any{
				"region":   region,
				"language": providers.ProviderNullableString(lang),
				"type":     providers.ProviderNullableString(kind),
				"total":    providers.ProviderNullableNumber(total),
				"raw":      object,
			})
		}
		return map[string]any{"regions": regions}, nil
	}
}

func keywordDataObject(record map[string]any) (map[string]any, error) {
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com response did not include a data object.")
	}

	return data, nil
}

func keywordDataArray(record map[string]any) ([]any, error) {
	data, ok := record["data"].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com response did not include a data array.")
	}
	for _, item := range data {
		if _, ok := item.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com data item was not an object.")
		}
	}

	return data, nil
}

func keywordResource(item any) (map[string]any, error) {
	object, ok := item.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com resource was not an object.")
	}
	for _, field := range []string{"type", "id"} {
		if text, _ := object[field].(string); text == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keyword.com resource is missing "+field+".")
		}
	}
	attributes, _ := object["attributes"].(map[string]any)
	if attributes == nil {
		attributes = map[string]any{}
	}

	return map[string]any{"type": object["type"], "id": object["id"], "attributes": attributes, "raw": object}, nil
}

func keywordStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			if errors, ok := object["errors"].([]any); ok {
				for _, item := range errors {
					if errObject, ok := item.(map[string]any); ok {
						for _, field := range []string{"message", "title"} {
							if text, _ := errObject[field].(string); text != "" {
								message = text
								break
							}
						}
					}
					if message != "" {
						break
					}
				}
			}
			if message == "" {
				for _, field := range []string{"message", "error"} {
					if text, _ := object[field].(string); text != "" {
						message = text
						break
					}
				}
			}
		}
	}
	if message == "" {
		message = "Keyword.com request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
