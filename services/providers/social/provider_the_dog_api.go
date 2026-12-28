package social

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const theDogAPIBaseURL = "https://api.thedogapi.com/v1"

type theDogAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheDogAPIExecutor() *theDogAPIExecutor {
	return &theDogAPIExecutor{client: http.DefaultClient, baseURL: theDogAPIBaseURL}
}

func (e *theDogAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "The Dog API",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "the_dog_api.get_image":
				_, err := providers.ProviderInputString(input, "imageId")
				return err
			case "the_dog_api.get_breed":
				_, err := providers.ProviderInputString(input, "breedId")
				return err
			case "the_dog_api.search_breeds":
				_, err := providers.ProviderInputString(input, "query")
				return err
			case "the_dog_api.create_favourite", "the_dog_api.create_vote":
				_, err := providers.ProviderInputString(input, "imageId")
				return err
			case "the_dog_api.delete_favourite":
				_, err := providers.ProviderInputString(input, "favouriteId")
				return err
			case "the_dog_api.delete_vote":
				_, err := providers.ProviderInputString(input, "voteId")
				return err
			case "the_dog_api.search_images":
				if format := providers.ProviderOptionalString(input, "format"); format != "" && format != "json" {
					return contract.Errorf(contract.ErrInvalidInput, "search_images currently supports format=json only.")
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			sets := map[string][]string{
				"the_dog_api.search_images":   {"limit", "page", "order", "size", "mime_types", "has_breeds", "breed_ids", "category_ids", "include_breeds"},
				"the_dog_api.list_breeds":     {"limit", "page"},
				"the_dog_api.list_favourites": {"subId", "limit", "page", "order"},
				"the_dog_api.list_votes":      {"subId", "limit", "page", "order"},
			}
			for _, key := range sets[action] {
				if value := input[key]; value != nil {
					query[key] = providers.ProviderQueryString(value)
				}
			}
			if action == "the_dog_api.search_breeds" {
				query["q"] = providers.ProviderOptionalString(input, "query")
			}
			return query
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "the_dog_api.create_favourite":
				return map[string]any{"image_id": input["imageId"], "sub_id": input["subId"]}, nil
			case "the_dog_api.create_vote":
				return map[string]any{"image_id": input["imageId"], "value": input["value"], "sub_id": input["subId"]}, nil
			}
			return input, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			key := "imageId"
			if strings.HasPrefix(path, "/breeds/") {
				key = "breedId"
			} else if strings.HasPrefix(path, "/favourites/") {
				key = "favouriteId"
			} else if strings.HasPrefix(path, "/votes/") {
				key = "voteId"
			}
			id, err := providers.ProviderInputString(input, key)
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			key := map[string]string{
				"the_dog_api.search_images": "images", "the_dog_api.get_image": "image",
				"the_dog_api.list_breeds": "breeds", "the_dog_api.search_breeds": "breeds", "the_dog_api.get_breed": "breed",
				"the_dog_api.list_favourites": "favourites", "the_dog_api.list_votes": "votes",
			}[action]
			if key != "" {
				return map[string]any{key: payload}, nil
			}
			return map[string]any{"result": payload}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"the_dog_api.search_images":    {Path: "/images/search"},
			"the_dog_api.get_image":        {Path: "/images/__ID__"},
			"the_dog_api.list_breeds":      {Path: "/breeds"},
			"the_dog_api.search_breeds":    {Path: "/breeds/search"},
			"the_dog_api.get_breed":        {Path: "/breeds/__ID__"},
			"the_dog_api.list_favourites":  {Path: "/favourites"},
			"the_dog_api.create_favourite": {Method: http.MethodPost, Path: "/favourites", ForwardInput: true},
			"the_dog_api.delete_favourite": {Method: http.MethodDelete, Path: "/favourites/__ID__"},
			"the_dog_api.list_votes":       {Path: "/votes"},
			"the_dog_api.create_vote":      {Method: http.MethodPost, Path: "/votes", ForwardInput: true},
			"the_dog_api.delete_vote":      {Method: http.MethodDelete, Path: "/votes/__ID__"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
