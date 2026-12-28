package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const weaviateDefaultBaseURL = "https://api.weaviate.io"

type weaviateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWeaviateExecutor() *weaviateExecutor {
	return &weaviateExecutor{client: http.DefaultClient, baseURL: weaviateDefaultBaseURL}
}

func (e *weaviateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth := providers.APIKeyHeader("Authorization", "Bearer ")
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Weaviate",
		BaseURL: e.baseURL,
		Auth:    auth,
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			var credential struct {
				APIKey  string `json:"apiKey"`
				BaseURL string `json:"baseUrl"`
			}
			resolved, secret, err := providers.ResolveAPIKeySecret(credentials, "Weaviate", auth)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Weaviate Connection credential must be JSON with an apiKey and baseUrl.")
			}
			baseURL := strings.TrimRight(strings.TrimSpace(credential.BaseURL), "/")
			if baseURL == "" || (!strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://")) {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Weaviate Connection credential needs an http(s) baseUrl.")
			}
			return baseURL, resolved, secret, nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			prepared := make(map[string]any, len(input)+1)
			for key, value := range input {
				prepared[key] = value
			}
			if value, ok := input["className"]; ok {
				prepared["class"] = value
			}
			if value, ok := input["consistencyLevel"]; ok {
				prepared["consistency_level"] = value
			}
			if value, ok := input["nodeName"]; ok {
				prepared["node_name"] = value
			}
			return prepared, nil
		},
		Validate: func(_ string, input map[string]any) error {
			for _, key := range []string{"offset", "limit"} {
				if _, ok := input[key]; !ok {
					continue
				}
				value, _, err := providers.ProviderOptionalInt(input, key)
				if err != nil {
					return err
				}
				if value < 0 {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", key)
				}
			}
			return nil
		},
		ExtraHeaders: func(_ string, input map[string]any) map[string]string {
			if consistency, ok := input["consistency"].(bool); ok {
				if consistency {
					return map[string]string{"consistency": "true"}
				}
				return map[string]string{"consistency": "false"}
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"weaviate.get_instance_metadata": {
				Method: http.MethodGet,
				Path:   "/v1/meta",
			},
			"weaviate.list_collections": {
				Method: http.MethodGet,
				Path:   "/v1/schema",
			},
			"weaviate.get_collection": {
				Method:     http.MethodGet,
				Path:       "/v1/schema/{className}",
				PathParams: map[string]string{"className": "className"},
			},
			"weaviate.list_objects": {
				Method:   http.MethodGet,
				Path:     "/v1/objects",
				Query:    []string{"class", "tenant", "after", "offset", "limit", "include", "sort", "order"},
				Required: []string{"class"},
			},
			"weaviate.get_object": {
				Method:     http.MethodGet,
				Path:       "/v1/objects/{className}/{id}",
				PathParams: map[string]string{"className": "className", "id": "id"},
				Required:   []string{"className", "id"},
				Query:      []string{"include", "consistency_level", "node_name", "tenant"},
			},
		},
		Message: func(payload any, _ int) string {
			record, _ := payload.(map[string]any)
			if errors, ok := record["error"].([]any); ok && len(errors) > 0 {
				if first, ok := errors[0].(map[string]any); ok {
					if message, ok := first["message"].(string); ok && message != "" {
						return message
					}
				}
			}
			return providers.ProviderRESTPayloadMessage(payload)
		},
		Transform: weaviateTransform,
	}, req)
}

func weaviateTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weaviate returned an invalid payload.")
	}
	switch action {
	case "weaviate.get_instance_metadata":
		return map[string]any{"meta": record, "raw": record}, nil
	case "weaviate.list_collections":
		classes, _ := record["classes"].([]any)
		if classes == nil {
			classes = []any{}
		}
		return map[string]any{
			"classes":    classes,
			"name":       providers.ProviderStringValue(record["name"]),
			"maintainer": providers.ProviderStringValue(record["maintainer"]),
			"raw":        record,
		}, nil
	case "weaviate.get_collection":
		return map[string]any{"collection": record, "raw": record}, nil
	case "weaviate.list_objects":
		objects, _ := record["objects"].([]any)
		if objects == nil {
			objects = []any{}
		}
		total := float64(len(objects))
		if number, ok := record["totalResults"].(float64); ok {
			total = number
		}
		return map[string]any{"objects": objects, "totalResults": total, "raw": record}, nil
	default:
		return map[string]any{"object": record, "raw": record}, nil
	}
}
