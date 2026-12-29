package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const freepikDefaultBaseURL = "https://api.magnific.com"

type freepikExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFreepikExecutor() *freepikExecutor {
	return &freepikExecutor{client: http.DefaultClient, baseURL: freepikDefaultBaseURL}
}

func (e *freepikExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Freepik",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-magnific-api-key", ""),
		Routes: map[string]providers.RESTRoute{
			"freepik.search_resources": {
				Path: "/v1/resources",
			},
			"freepik.get_resource": {
				Path:       "/v1/resources/{resourceId}",
				PathParams: map[string]string{"resourceId": "resourceId"},
			},
			"freepik.download_resource": {
				Path:       "/v1/resources/{resourceId}/download",
				PathParams: map[string]string{"resourceId": "resourceId"},
			},
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "freepik.search_resources":
				filters, _ := input["filters"].(map[string]any)
				if _, hasIDs := filters["ids"]; hasIDs && len(filters) > 1 {
					return contract.Errorf(contract.ErrInvalidInput, "ids cannot be combined with other filters.")
				}
			case "freepik.get_resource", "freepik.download_resource":
				if err := freepikPathValue(input, "resourceId"); err != nil {
					return err
				}
				if action == "freepik.download_resource" {
					if providers.ProviderOptionalString(input, "format") != "" && providers.ProviderOptionalString(input, "imageSize") != "" {
						return contract.Errorf(contract.ErrInvalidInput, "format and imageSize cannot be used together.")
					}
				}
			}
			return nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if action != "freepik.download_resource" {
				return path, nil
			}
			format := providers.ProviderOptionalString(input, "format")
			if format == "" {
				return path, nil
			}
			return path + "/" + providers.JSEncode(format), nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action == "freepik.search_resources" {
				return freepikSearchQuery(input)
			}
			if providers.ProviderOptionalString(input, "imageSize") != "" {
				return map[string]string{"image_size": providers.ProviderOptionalString(input, "imageSize")}
			}
			return nil
		},
		ExtraHeaders: func(_ string, input map[string]any) map[string]string {
			if language := providers.ProviderOptionalString(input, "acceptLanguage"); language != "" {
				return map[string]string{"accept-language": language}
			}
			return nil
		},
		Message: freepikErrorMessage,
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Freepik returned a non-object response.")
			}
			switch action {
			case "freepik.search_resources":
				items, ok := record["data"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freepik resources response is missing data.")
				}
				meta, _ := record["meta"].(map[string]any)
				if meta == nil {
					meta = map[string]any{}
				}
				return map[string]any{"resources": items, "meta": meta, "raw": record}, nil
			case "freepik.get_resource":
				data, ok := record["data"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freepik resource response is missing data.")
				}
				return map[string]any{"resource": data, "raw": record}, nil
			case "freepik.download_resource":
				data, ok := record["data"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freepik download response is missing data.")
				}
				filename, _ := data["filename"].(string)
				downloadURL, _ := data["url"].(string)
				if filename == "" || downloadURL == "" {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freepik download response is missing filename or url.")
				}
				return map[string]any{
					"filename":  filename,
					"url":       downloadURL,
					"signedUrl": providers.ProviderNullableString(data["signed_url"]),
					"prompt":    providers.ProviderNullableString(data["prompt"]),
					"raw":       record,
				}, nil
			default:
				return record, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freepikSearchQuery(input map[string]any) map[string]string {
	query := map[string]string{}
	filters, _ := input["filters"].(map[string]any)
	freepikSetQuery(query, "page", input["page"])
	freepikSetQuery(query, "limit", input["limit"])
	freepikSetQuery(query, "order", input["order"])
	freepikSetQuery(query, "term", input["term"])
	if filters == nil {
		return query
	}
	freepikAppendNested(query, "content_type", filters["contentType"], []string{"photo", "psd", "vector"})
	freepikAppendNested(query, "orientation", filters["orientation"], []string{"landscape", "portrait", "square", "panoramic"})
	freepikAppendNested(query, "license", filters["license"], []string{"freemium", "premium"})
	freepikAppendNested(query, "people", filters["people"], []string{"include", "exclude", "number", "age", "gender", "ethnicity"})
	freepikSetQuery(query, "filters[period]", filters["period"])
	freepikSetQuery(query, "filters[color]", filters["color"])
	freepikSetQuery(query, "filters[author]", filters["author"])
	freepikAppendNested(query, "ai-generated", filters["aiGenerated"], []string{"excluded", "only"})
	freepikAppendNested(query, "vector", filters["vector"], []string{"type", "style"})
	freepikAppendNested(query, "psd", filters["psd"], []string{"type"})
	freepikSetQuery(query, "filters[ids]", filters["ids"])
	return query
}

func freepikSetQuery(query map[string]string, key string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query[key] = typed
		}
	case float64:
		query[key] = fmt.Sprintf("%.0f", typed)
	case int:
		query[key] = fmt.Sprintf("%d", typed)
	}
}

func freepikAppendNested(query map[string]string, upstream string, value any, keys []string) {
	values, ok := value.(map[string]any)
	if !ok {
		return
	}
	for _, key := range keys {
		if child, ok := values[key]; ok && child != nil {
			query[fmt.Sprintf("filters[%s][%s]", upstream, key)] = providers.ProviderStringValue(child)
		}
	}
}

func freepikPathValue(input map[string]any, key string) error {
	switch typed := input[key].(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return nil
		}
	case float64, int:
		return nil
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
}

func freepikErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("Freepik request failed with HTTP %d", status)
	}
	for _, key := range []string{"message", "error", "detail"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if problem, ok := record["problem"].(map[string]any); ok {
		if value, ok := problem["message"].(string); ok && value != "" {
			return value
		}
	}
	return fmt.Sprintf("Freepik request failed with HTTP %d", status)
}
