package social

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const theCatAPIBaseURL = "https://api.thecatapi.com/v1"

type theCatAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheCatAPIExecutor() *theCatAPIExecutor {
	return &theCatAPIExecutor{client: http.DefaultClient, baseURL: theCatAPIBaseURL}
}

func (e *theCatAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "The Cat API",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "the_cat_api.get_image":
				_, err := providers.ProviderInputString(input, "imageId")
				return err
			case "the_cat_api.get_breed":
				_, err := providers.ProviderInputString(input, "breedId")
				return err
			case "the_cat_api.search_breeds":
				_, err := providers.ProviderInputString(input, "query")
				return err
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "the_cat_api.search_breeds":
				query["q"] = providers.ProviderOptionalString(input, "query")
			case "the_cat_api.list_breeds":
				for _, key := range []string{"limit", "page"} {
					if value := input[key]; value != nil {
						query[key] = providers.ProviderQueryString(value)
					}
				}
			case "the_cat_api.search_images":
				for src, dst := range map[string]string{
					"limit": "limit", "page": "page", "order": "order", "size": "size", "mimeTypes": "mime_types",
					"hasBreeds": "has_breeds", "breedIds": "breed_ids", "categoryIds": "category_ids",
					"includeBreeds": "include_breeds", "includeCategories": "include_categories", "format": "format",
				} {
					if value := input[src]; value != nil {
						query[dst] = providers.ProviderQueryString(value)
					}
				}
			}
			return query
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			key := "imageId"
			if strings.HasPrefix(path, "/breeds/") {
				key = "breedId"
			}
			id, err := providers.ProviderInputString(input, key)
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "the_cat_api.search_images":
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "The Cat API image search response must be an array.")
				}
				images := make([]any, 0, len(items))
				for _, item := range items {
					if normalized := theCatAPINormalizeImage(item); normalized != nil {
						images = append(images, normalized)
					}
				}
				return map[string]any{"images": images}, nil
			case "the_cat_api.get_image":
				normalized := theCatAPINormalizeImage(payload)
				if normalized == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "The Cat API image response is missing id or url.")
				}
				return map[string]any{"image": normalized}, nil
			case "the_cat_api.list_breeds", "the_cat_api.search_breeds":
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "The Cat API breeds response must be an array.")
				}
				breeds := make([]any, 0, len(items))
				for _, item := range items {
					if normalized := theCatAPINormalizeBreed(item); normalized != nil {
						breeds = append(breeds, normalized)
					}
				}
				return map[string]any{"breeds": breeds}, nil
			case "the_cat_api.get_breed":
				normalized := theCatAPINormalizeBreed(payload)
				if normalized == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "The Cat API breed response is missing id or name.")
				}
				return map[string]any{"breed": normalized}, nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"the_cat_api.search_images": {Path: "/images/search"},
			"the_cat_api.get_image":     {Path: "/images/__ID__"},
			"the_cat_api.list_breeds":   {Path: "/breeds"},
			"the_cat_api.search_breeds": {Path: "/breeds/search"},
			"the_cat_api.get_breed":     {Path: "/breeds/__ID__"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func theCatAPINormalizeBreed(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok || providers.ProviderOptionalString(record, "id") == "" || providers.ProviderOptionalString(record, "name") == "" {
		return nil
	}
	return record
}

func theCatAPINormalizeImage(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok || providers.ProviderOptionalString(record, "id") == "" || providers.ProviderOptionalString(record, "url") == "" {
		return nil
	}
	breeds := []any{}
	if items, ok := record["breeds"].([]any); ok {
		for _, item := range items {
			if breed := theCatAPINormalizeBreed(item); breed != nil {
				breeds = append(breeds, breed)
			}
		}
	}
	categories := []any{}
	if items, ok := record["categories"].([]any); ok {
		for _, item := range items {
			if cat, ok := item.(map[string]any); ok && cat["id"] != nil && providers.ProviderOptionalString(cat, "name") != "" {
				categories = append(categories, cat)
			}
		}
	}
	return map[string]any{
		"id": record["id"], "url": record["url"], "width": record["width"], "height": record["height"],
		"breeds": breeds, "categories": categories, "raw": record,
	}
}
