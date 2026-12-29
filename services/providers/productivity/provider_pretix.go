package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pretixAPIBaseURL = "https://pretix.eu"

type pretixExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPretixExecutor() *pretixExecutor {
	return &pretixExecutor{client: http.DefaultClient, baseURL: pretixAPIBaseURL}
}

var pretixActionNames = map[string]bool{
	"pretix.list_organizers": true,
	"pretix.get_organizer":   true,
	"pretix.list_events":     true,
	"pretix.get_event":       true,
	"pretix.list_items":      true,
	"pretix.get_item":        true,
	"pretix.list_orders":     true,
	"pretix.get_order":       true,
}

type pretixCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

func (e *pretixExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pretixActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The pretix Connection has no api_key credential.")
	}
	var credential pretixCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The pretix Connection credential must be JSON with an apiKey and baseUrl.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The pretix Connection credential needs an apiKey.")
	}
	baseURL := e.baseURL
	if credential.BaseURL != "" {
		parsed, err := url.Parse(strings.TrimSpace(credential.BaseURL))
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The pretix baseUrl must be a valid HTTPS URL.")
		}
		baseURL = strings.TrimRight(parsed.String(), "/")
	}

	query := url.Values{}
	path := ""
	outputKey := ""
	switch req.ActionID {
	case "pretix.list_organizers":
		path, outputKey = "/api/v1/organizers/", "organizers"
		pretixPageQuery(query, req.Input)
	case "pretix.get_organizer":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/", "organizer"
	case "pretix.list_events":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/", "events"
		pretixPageQuery(query, req.Input)
	case "pretix.get_event":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		event, err := pretixSegment(req.Input, "event")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/"+event+"/", "event"
	case "pretix.list_items":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		event, err := pretixSegment(req.Input, "event")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/"+event+"/items/", "items"
		pretixPageQuery(query, req.Input)
	case "pretix.get_item":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		event, err := pretixSegment(req.Input, "event")
		if err != nil {
			return nil, err
		}
		item, err := pretixSegment(req.Input, "itemId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/"+event+"/items/"+item+"/", "item"
	case "pretix.list_orders":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		event, err := pretixSegment(req.Input, "event")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/"+event+"/orders/", "orders"
		pretixPageQuery(query, req.Input)
		for inputKey, queryKey := range map[string]string{"status": "status", "search": "search", "modifiedSince": "modified_since"} {
			if value := providers.ProviderOptionalString(req.Input, inputKey); value != "" {
				query.Set(queryKey, value)
			}
		}
	case "pretix.get_order":
		org, err := pretixSegment(req.Input, "organizer")
		if err != nil {
			return nil, err
		}
		event, err := pretixSegment(req.Input, "event")
		if err != nil {
			return nil, err
		}
		code, err := pretixSegment(req.Input, "orderCode")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/organizers/"+org+"/events/"+event+"/orders/"+code+"/", "order"
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "authorization": "Token " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pretix returned an invalid response.")
	}
	if outputKey != "organizer" && outputKey != "event" && outputKey != "item" && outputKey != "order" {
		results, ok := record["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "pretix returned an invalid paginated response.")
		}
		count := len(results)
		if value, ok := providers.ProviderInteger(record["count"]); ok {
			count = value
		}
		var next, previous any
		if value, ok := record["next"].(string); ok {
			next = value
		}
		if value, ok := record["previous"].(string); ok {
			previous = value
		}
		return map[string]any{"count": count, "next": next, "previous": previous, outputKey: results}, nil
	}
	return map[string]any{outputKey: record}, nil
}

func pretixSegment(input map[string]any, name string) (string, error) {
	value := input[name]
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed), nil
	case float64:
		if typed == float64(int(typed)) {
			return strconv.Itoa(int(typed)), nil
		}
	case string:
		if strings.TrimSpace(typed) != "" {
			return providers.JSEncode(strings.TrimSpace(typed)), nil
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "pretix %s is required.", name)
}

func pretixPageQuery(query url.Values, input map[string]any) {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", strconv.Itoa(page))
	}
	if ordering := providers.ProviderOptionalString(input, "ordering"); ordering != "" {
		query.Set("ordering", ordering)
	}
}
