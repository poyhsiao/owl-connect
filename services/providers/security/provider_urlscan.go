package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const urlscanAPIBaseURL = "https://urlscan.io"

type urlscanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUrlscanExecutor() *urlscanExecutor {
	return &urlscanExecutor{client: http.DefaultClient, baseURL: urlscanAPIBaseURL}
}

func (e *urlscanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "urlscan.io", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	query := url.Values{}
	var body map[string]any
	switch strings.TrimPrefix(req.ActionID, "urlscan.") {
	case "submit_scan":
		method, path = http.MethodPost, "/api/v1/scan/"
		tags, err := urlscanOptionalStrings(input, "tags")
		if err != nil {
			return nil, err
		}
		overrideSafety, _, err := providers.ProviderOptionalBool(input, "overrideSafety")
		if err != nil {
			return nil, err
		}
		var safety any
		if _, exists := input["overrideSafety"]; exists {
			safety = overrideSafety
		}
		body = providers.ProviderCompactMap(map[string]any{
			"url":            providers.ProviderOptionalString(input, "url"),
			"visibility":     providers.ProviderOptionalString(input, "visibility"),
			"tags":           tags,
			"customagent":    providers.ProviderOptionalString(input, "customagent"),
			"referer":        providers.ProviderOptionalString(input, "referer"),
			"overrideSafety": safety,
			"country":        providers.ProviderOptionalString(input, "country"),
		})
		if body["url"] == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a non-empty string.")
		}
	case "get_result":
		uuid, err := providers.ProviderInputString(input, "uuid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v1/result/"+providers.JSEncode(uuid)+"/"
	case "search_scans":
		method, path = http.MethodGet, "/api/v1/search/"
		searchQuery := providers.ProviderOptionalString(input, "query")
		if searchQuery == "" {
			searchQuery = "*"
		}
		query.Set("q", searchQuery)
		if size, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
			return nil, err
		} else if ok {
			query.Set("size", strconv.Itoa(size))
		}
		if after := urlscanSearchAfter(input["searchAfter"]); after != "" {
			query.Set("search_after", after)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "urlscan.io", providers.JSONAPIRequest{
		Method:             method,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		Body:               body,
		ErrorMessageFields: []string{"message", "description", "error"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "urlscan.io returned an invalid JSON response.")
	}
	switch strings.TrimPrefix(req.ActionID, "urlscan.") {
	case "submit_scan":
		out := map[string]any{}
		for upstream, target := range map[string]string{
			"message": "message", "uuid": "uuid", "result": "resultUrl", "api": "apiUrl",
			"visibility": "visibility", "url": "url", "country": "country", "options": "options",
		} {
			if value, exists := record[upstream]; exists && value != nil {
				out[target] = value
			}
		}
		for _, required := range []string{"message", "uuid", "resultUrl", "apiUrl", "visibility", "url"} {
			if text, ok := out[required].(string); !ok || text == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "urlscan.io scan response is missing %s.", required)
			}
		}
		return out, nil
	case "get_result":
		return map[string]any{"uuid": input["uuid"], "result": record}, nil
	default:
		results, ok := record["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "urlscan.io search results are invalid.")
		}
		out := map[string]any{"results": results, "raw": record}
		if total, ok := record["total"]; ok {
			out["total"] = total
		}
		if hasMore, ok := record["has_more"].(bool); ok {
			out["hasMore"] = hasMore
		}
		if len(results) > 0 {
			last, ok := results[len(results)-1].(map[string]any)
			if ok {
				if sortValues, ok := last["sort"].([]any); ok {
					parts := make([]any, 0, len(sortValues))
					for _, item := range sortValues {
						switch item.(type) {
						case string, float64, int:
							parts = append(parts, item)
						}
					}
					if len(parts) > 0 {
						out["nextSearchAfter"] = parts
					}
				}
			}
		}
		return out, nil
	}
}

func urlscanOptionalStrings(input map[string]any, name string) ([]string, error) {
	items, ok, err := providers.ProviderOptionalStrings(input, name)
	if err != nil || !ok {
		return nil, err
	}
	return items, nil
}

func urlscanSearchAfter(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text := strings.TrimSpace(providers.ProviderStringValue(item)); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ",")
}
