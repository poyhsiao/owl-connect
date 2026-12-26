package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const conductorAPIBaseURL = "https://api.cm.conductor.com"

type conductorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConductorExecutor() *conductorExecutor {
	return &conductorExecutor{client: http.DefaultClient, baseURL: conductorAPIBaseURL}
}

func (e *conductorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "conductor.list_websites", "conductor.list_segments", "conductor.get_statistics",
		"conductor.list_pages", "conductor.get_page", "conductor.list_issues", "conductor.list_affected_pages":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Conductor", providers.APIKeyHeader("Authorization", "token "))
	if err != nil {
		return nil, err
	}

	var path string
	var query url.Values
	wrapper := "array"
	var required, optional []string
	switch req.ActionID {
	case "conductor.list_websites":
		path = "/v2/entities/websites"
	case "conductor.list_segments":
		path = "/v2/entities/segments"
		required = []string{"website_id"}
	case "conductor.get_statistics":
		path = "/v2/data/statistics"
		required, optional = []string{"website_id", "scope"}, []string{"captured_at"}
		wrapper = "object"
	case "conductor.list_pages":
		path = "/v2/data/pages"
		query, err = conductorPagesQuery(req.Input)
		wrapper = "object"
	case "conductor.get_page":
		path = "/v2/data/page"
		required = []string{"website_id", "url"}
		wrapper = "object"
	case "conductor.list_issues":
		path = "/v2/data/issues"
		required, optional = []string{"website_id", "scope"}, []string{"captured_at"}
	case "conductor.list_affected_pages":
		path = "/v2/data/affected_pages"
		required, optional = []string{"website_id", "issue"}, []string{"page", "per_page"}
		wrapper = "object"
	}
	if err != nil {
		return nil, err
	}
	if len(required) > 0 {
		query, err = conductorQuery(req.Input, append(required, optional...)...)
		if err != nil {
			return nil, err
		}
		for _, name := range required {
			if query.Get(name) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := conductorDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Conductor response must be a JSON object.")
	}
	if wrapper == "array" {
		if _, ok := record["data"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Conductor response data must be an array.")
		}
	} else if _, ok := record["data"].(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Conductor response data must be an object.")
	}
	out := map[string]any{"data": record["data"], "raw": record}
	if value, exists := record["data_captured_at"]; exists {
		if value == nil {
			out["data_captured_at"] = nil
		} else {
			out["data_captured_at"] = value
		}
	}
	if value, exists := record["is_data_golden"]; exists {
		out["is_data_golden"] = value
	}

	return out, nil
}

func conductorQuery(input map[string]any, names ...string) (url.Values, error) {
	query := url.Values{}
	for _, name := range names {
		switch value := input[name].(type) {
		case nil:
		case string:
			if strings.TrimSpace(value) != "" {
				query.Set(name, value)
			}
		case float64:
			query.Set(name, providers.ProviderStringValue(value))
		case int:
			query.Set(name, providers.ProviderStringValue(value))
		case bool:
			query.Set(name, providers.ProviderStringValue(value))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", name)
		}
	}
	return query, nil
}

func conductorPagesQuery(input map[string]any) (url.Values, error) {
	page, pagePresent, err := providers.ProviderOptionalNumber(input, "page")
	if err != nil {
		return nil, err
	}
	cursor := providers.ProviderOptionalString(input, "page_cursor")
	if pagePresent && cursor != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page and page_cursor cannot be used together.")
	}
	perPage, perPagePresent, err := providers.ProviderOptionalNumber(input, "per_page")
	if err != nil {
		return nil, err
	}
	if !perPagePresent {
		return nil, contract.Errorf(contract.ErrInvalidInput, "per_page must be a number.")
	}
	query, err := conductorQuery(input, "website_id", "sort", "direction")
	if err != nil {
		return nil, err
	}
	query.Set("per_page", providers.ProviderStringValue(perPage))
	if pagePresent {
		query.Set("page", providers.ProviderStringValue(page))
	}
	if cursor != "" {
		query.Set("page_cursor", cursor)
	}
	return query, nil
}

func conductorDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Conductor returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "code"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return value, strings.TrimSpace(text)
				}
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
