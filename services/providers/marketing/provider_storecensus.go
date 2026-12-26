package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const storecensusAPIBaseURL = "https://www.storecensus.com/api/v1"

type storecensusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStorecensusExecutor() *storecensusExecutor {
	return &storecensusExecutor{client: http.DefaultClient, baseURL: storecensusAPIBaseURL}
}

func (e *storecensusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "StoreCensus", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	callURL := ""
	var body any
	switch req.ActionID {
	case "storecensus.get_website":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		path = "/website/" + providers.JSEncode(domain)
		if sections, _, err := providers.ProviderStringList(input, "sections"); err == nil && len(sections) > 0 {
			callURL = e.baseURL + path + "?sections=" + providers.JSEncode(strings.Join(sections, ","))
		}
	case "storecensus.search_stores":
		method = http.MethodPost
		path = "/stores"
		body = providers.ProviderPickMap(input, "filters", "sort", "pageSize", "cursor", "sections")
	case "storecensus.list_apps":
		path = "/apps"
		query := providers.ProviderQuery(input, []string{"page", "pageSize", "app_id", "minRating", "search", "categoryId"}, nil)
		if len(query) > 0 {
			callURL = e.baseURL + path + "?" + query.Encode()
		}
	case "storecensus.list_app_categories":
		path = "/app-categories"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if callURL == "" {
		callURL = e.baseURL + path
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: callURL, Headers: headers, Body: body,
	}, "StoreCensus", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "StoreCensus response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "storecensus.get_website":
		return map[string]any{"website": payload}, nil
	case "storecensus.search_stores":
		data, dataOK := payload["data"].([]any)
		pagination, pageOK := payload["pagination"].(map[string]any)
		if !dataOK || !pageOK {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "StoreCensus stores response is invalid."), secret)
		}
		return map[string]any{
			"stores": data, "pagination": pagination,
			"filters": objectOrEmpty(payload["filters"]), "sort": objectOrEmpty(payload["sort"]),
			"sections": arrayOrEmpty(payload["sections"]),
		}, nil
	case "storecensus.list_apps":
		data, dataOK := payload["data"].([]any)
		pagination, pageOK := payload["pagination"].(map[string]any)
		if !dataOK || !pageOK {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "StoreCensus apps response is invalid."), secret)
		}
		return map[string]any{"apps": data, "pagination": pagination, "filters": objectOrEmpty(payload["filters"])}, nil
	default:
		categories, ok := payload["data"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "StoreCensus app categories response is invalid."), secret)
		}
		total := len(categories)
		if integer, ok := providers.ProviderInteger(payload["total"]); ok {
			total = integer
		}
		return map[string]any{"categories": categories, "total": total}, nil
	}
}

func objectOrEmpty(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}
	}
	return object
}

func arrayOrEmpty(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}
