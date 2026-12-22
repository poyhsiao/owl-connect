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

const drimifyBaseURL = "https://endpoint.drimify.com"

// drimifyExecutor implements the Drimify app data collection actions.
type drimifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDrimifyExecutor() *drimifyExecutor {
	return &drimifyExecutor{client: http.DefaultClient, baseURL: drimifyBaseURL}
}

func (e *drimifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "drimify.list_app_data_collections":
		return e.listAppDataCollections(ctx, req)
	case "drimify.get_app_data_collection":
		return e.getAppDataCollection(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *drimifyExecutor) listAppDataCollections(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	page := 1
	if value, ok := req.Input["page"]; ok && value != nil {
		number, ok, err := providers.ProviderOptionalInt(req.Input, "page")
		if err != nil {
			return nil, err
		}
		if !ok || number <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		page = number
	}
	itemsPerPage := 500
	if value, ok := req.Input["itemsPerPage"]; ok && value != nil {
		if number, isNumber := value.(float64); isNumber && number == float64(int(number)) {
			itemsPerPage = int(number)
		}
	}
	if itemsPerPage < 0 || itemsPerPage > 500 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "itemsPerPage must be between 0 and 500.")
	}
	app := providers.ProviderOptionalString(req.Input, "app")
	createdSince := providers.ProviderOptionalString(req.Input, "createdSince")
	if createdSince != "" && app == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "app is required when createdSince is provided.")
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("itemsPerPage", strconv.Itoa(itemsPerPage))
	for name, value := range map[string]string{
		"app": app, "sessionId": providers.ProviderOptionalString(req.Input, "sessionId"), "createdSince": createdSince,
	} {
		if value != "" {
			query.Set(name, value)
		}
	}

	payload, err := e.request(ctx, req, "/api/app_data_collections", query)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Drimify response must be an array.")
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Drimify response must contain objects.")
		}
		records = append(records, record)
	}

	return map[string]any{"records": records, "count": len(records), "page": page, "itemsPerPage": itemsPerPage}, nil
}

func (e *drimifyExecutor) getAppDataCollection(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	id, err := providers.ProviderInputString(req.Input, "id")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, req, "/api/app_data_collections/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Drimify response must be an object.")
	}

	return map[string]any{"record": record}, nil
}

func (e *drimifyExecutor) request(ctx context.Context, req contract.ExecuteRequest, path string, query url.Values) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Drimify", providers.APIKeyHeader("X-AUTH-TOKEN", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := drimifyPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(drimifyErrorMessage(payload), auth.HeaderValue))
	}

	return payload, nil
}

func drimifyPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func drimifyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"detail", "title", "message"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return "Drimify request failed"
}
