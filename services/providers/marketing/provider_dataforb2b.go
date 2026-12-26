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

const dataForB2BAPIBaseURL = "https://api.dataforb2b.ai"

type dataForB2BExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDataForB2BExecutor() *dataForB2BExecutor {
	return &dataForB2BExecutor{client: http.DefaultClient, baseURL: dataForB2BAPIBaseURL}
}

var dataForB2BActionRequests = map[string]struct {
	method string
	path   string
}{
	"dataforb2b.get_account":      {http.MethodGet, "/account"},
	"dataforb2b.search_people":    {http.MethodPost, "/search/people"},
	"dataforb2b.search_companies": {http.MethodPost, "/search/companies"},
	"dataforb2b.count_results":    {http.MethodPost, "/search/count"},
	"dataforb2b.enrich_profile":   {http.MethodPost, "/enrich/profile"},
	"dataforb2b.enrich_company":   {http.MethodPost, "/enrich/company"},
	"dataforb2b.typeahead":        {http.MethodGet, "/typeahead"},
}

var dataForB2BFilterOperators = map[string]bool{
	"=": true, ">": true, ">=": true, "<": true, "<=": true, "between": true, "in": true, "like": true,
}

func (e *dataForB2BExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	request, supported := dataForB2BActionRequests[req.ActionID]
	if !supported {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DataForB2B", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}

	if err := dataForB2BValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	target := e.baseURL + request.path
	call := providers.ProviderCall{
		Method:  request.method,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if request.method == http.MethodGet {
		query := url.Values{}
		for key, value := range req.Input {
			if text := dataForB2BScalar(value); text != "" {
				query.Set(key, text)
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	} else {
		call.Body = req.Input
	}
	call.URL = target

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dataForB2BErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(http.StatusBadGateway, "DataForB2B returned a non-object response."), secret)
	}

	return payload, nil
}

func dataForB2BValidateInput(action string, input map[string]any) error {
	switch action {
	case "dataforb2b.search_people", "dataforb2b.search_companies", "dataforb2b.count_results":
		if filters, ok := input["filters"].(map[string]any); ok {
			return dataForB2BValidateFilterGroup(filters)
		}
	case "dataforb2b.enrich_profile":
		for _, key := range []string{"enrich_profile", "enrich_work_email", "enrich_personal_email", "enrich_phone", "enrich_github"} {
			if enabled, _ := input[key].(bool); enabled {
				return nil
			}
		}
		return contract.Errorf(contract.ErrInvalidInput, "At least one enrich option must be true.")
	case "dataforb2b.typeahead":
		if _, err := providers.ProviderInputString(input, "type"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "q"); err != nil {
			return err
		}
	}

	return nil
}

func dataForB2BValidateFilterGroup(group map[string]any) error {
	op, _ := group["op"].(string)
	conditions, ok := group["conditions"].([]any)
	if (op != "and" && op != "or") || !ok || len(conditions) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "Filter group requires op and non-empty conditions.")
	}
	for _, item := range conditions {
		node, ok := item.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "Filter node must be an object.")
		}
		_, hasLeaf := node["column"]
		_, hasType := node["type"]
		_, hasValue := node["value"]
		_, hasValue2 := node["value2"]
		_, hasOp := node["op"]
		_, hasConditions := node["conditions"]
		leaf := hasLeaf || hasType || hasValue || hasValue2
		groupNode := hasOp || hasConditions
		switch {
		case leaf && groupNode:
			return contract.Errorf(contract.ErrInvalidInput, "Filter node must be either a condition or a nested group.")
		case groupNode:
			if err := dataForB2BValidateFilterGroup(node); err != nil {
				return err
			}
		case leaf:
			column, _ := node["column"].(string)
			operator, _ := node["type"].(string)
			if strings.TrimSpace(column) == "" || !dataForB2BFilterOperators[operator] || !hasValue || (operator == "between" && !hasValue2) {
				return contract.Errorf(contract.ErrInvalidInput, "Filter condition requires column, type and value.")
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "Filter node must be either a condition or a nested group.")
		}
	}

	return nil
}

func dataForB2BScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}

func dataForB2BErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if detail, ok := record["detail"].(string); ok && detail != "" {
		return detail
	}
	if nested, ok := record["detail"].(map[string]any); ok {
		if message, ok := nested["error"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok {
		return message
	}

	return ""
}
