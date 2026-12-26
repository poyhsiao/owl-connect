package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const witaiAPIBaseURL = "https://api.wit.ai"

type WitAiRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var witaiRequiredFields = map[string][]string{
	"wit_ai.add_entity_keyword":  []string{"entityName", "keyword"},
	"wit_ai.add_keyword_synonym": []string{"entityName", "keyword", "synonym"},
	"wit_ai.add_trait_value":     []string{"traitName", "value"},
	"wit_ai.analyze_message":     []string{"text"},
	"wit_ai.create_entity":       []string{"name", "roles"},
	"wit_ai.create_intent":       []string{"name"},
	"wit_ai.create_trait":        []string{"name", "values"},
	"wit_ai.create_utterances":   []string{"utterances"},
	"wit_ai.delete_utterances":   []string{"utterances"},
	"wit_ai.detect_language":     []string{"text"},
	"wit_ai.get_app":             []string{"appId"},
	"wit_ai.get_entity":          []string{"entityName"},
	"wit_ai.get_intent":          []string{"intentName"},
	"wit_ai.get_trait":           []string{"traitName"},
	"wit_ai.list_apps":           []string{"limit"},
	"wit_ai.list_entities":       nil,
	"wit_ai.list_intents":        nil,
	"wit_ai.list_traits":         nil,
	"wit_ai.list_utterances":     []string{"limit"},
	"wit_ai.update_entity":       []string{"entityName", "name", "roles"},
}

var witaiRoutes = map[string]WitAiRoute{
	"wit_ai.add_entity_keyword": {
		Method:   "POST",
		Path:     "/entities/{entityName}/keywords",
		PathKeys: []string{"entityName"},
		Body:     []string{"keyword", "synonyms"},
	},
	"wit_ai.add_keyword_synonym": {
		Method:   "POST",
		Path:     "/entities/{entityName}/keywords/{keyword}/synonyms",
		PathKeys: []string{"entityName", "keyword"},
		Body:     []string{"synonym"},
	},
	"wit_ai.add_trait_value": {
		Method:   "POST",
		Path:     "/traits/{traitName}/values",
		PathKeys: []string{"traitName"},
		Body:     []string{"value"},
	},
	"wit_ai.analyze_message": {
		Method: "GET",
		Path:   "/message",
	},
	"wit_ai.create_entity": {
		Method: "POST",
		Path:   "/entities",
	},
	"wit_ai.create_intent": {
		Method: "POST",
		Path:   "/intents",
		Body:   []string{"name"},
	},
	"wit_ai.create_trait": {
		Method: "POST",
		Path:   "/traits",
	},
	"wit_ai.create_utterances": {
		Method: "POST",
		Path:   "/utterances",
	},
	"wit_ai.delete_utterances": {
		Method: "DELETE",
		Path:   "/utterances",
	},
	"wit_ai.detect_language": {
		Method: "GET",
		Path:   "/language",
	},
	"wit_ai.get_app": {
		Method:   "GET",
		Path:     "/apps/{appId}",
		PathKeys: []string{"appId"},
	},
	"wit_ai.get_entity": {
		Method:   "GET",
		Path:     "/entities/{entityName}",
		PathKeys: []string{"entityName"},
	},
	"wit_ai.get_intent": {
		Method:   "GET",
		Path:     "/intents/{intentName}",
		PathKeys: []string{"intentName"},
	},
	"wit_ai.get_trait": {
		Method:   "GET",
		Path:     "/traits/{traitName}",
		PathKeys: []string{"traitName"},
	},
	"wit_ai.list_apps": {
		Method: "GET",
		Path:   "/apps",
		Query:  []string{"limit", "offset"},
	},
	"wit_ai.list_entities": {
		Method: "GET",
		Path:   "/entities",
	},
	"wit_ai.list_intents": {
		Method: "GET",
		Path:   "/intents",
		Query:  []string{"limit", "offset"},
	},
	"wit_ai.list_traits": {
		Method: "GET",
		Path:   "/traits",
	},
	"wit_ai.list_utterances": {
		Method: "GET",
		Path:   "/utterances",
		Query:  []string{"limit", "offset"},
	},
	"wit_ai.update_entity": {
		Method:   "PUT",
		Path:     "/entities/{entityName}",
		PathKeys: []string{"entityName"},
	},
}

type WitAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWitAiExecutor() *WitAiExecutor {
	return &WitAiExecutor{client: http.DefaultClient, baseURL: witaiAPIBaseURL}
}

func (e *WitAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := witaiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "wit_ai", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range witaiRequiredFields[req.ActionID] {
		if err := witaiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := witaiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	if req.ActionID == "wit_ai.analyze_message" || req.ActionID == "wit_ai.detect_language" {
		if topN, ok, err := providers.ProviderOptionalNumber(input, "topN"); err == nil && ok {
			if topN < 1 || topN > 8 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "topN must be between 1 and 8.")
			}
		} else if err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := witaiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := witaiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	query.Set("v", witAiAPIVersion)
	if action, ok := witAiQueryMap[req.ActionID]; ok {
		for from, to := range action {
			if value, present := input[from]; present && value != nil {
				query.Set(to, providers.ProviderStringValue(value))
			}
		}
	}
	for _, key := range witAiJSONQueryKeys[req.ActionID] {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key), secret)
			}
			query.Set(key, string(encoded))
		}
	}
	for _, key := range witAiRepeatedQueryKeys[req.ActionID] {
		if value, ok := input[key]; ok && value != nil {
			items, err := providers.ProviderStringSlice(value, key)
			if err != nil {
				return nil, providers.ProviderRedactError(err, secret)
			}
			for _, item := range items {
				query.Add(key, item)
			}
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}

	var body any
	switch req.ActionID {
	case "wit_ai.create_utterances", "wit_ai.delete_utterances":
		rawUtterances, ok := input["utterances"].([]any)
		if !ok || len(rawUtterances) == 0 {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "utterances must be a non-empty array of objects."), secret)
		}
		for _, item := range rawUtterances {
			if _, ok := item.(map[string]any); !ok {
				return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "utterances must be a non-empty array of objects."), secret)
			}
		}
		body = rawUtterances
	case "wit_ai.create_entity", "wit_ai.update_entity":
		body, err = witAiEntityBody(input)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
	case "wit_ai.create_trait":
		body, err = witAiTraitBody(input)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
	default:
		body, err = witaiBuildBody(input, route, secret)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(witAiStatusError(status, providers.ProviderJSONErrorMessage(raw, "error", "message", "detail")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "wit_ai"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "wit_ai"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func witaiBuildBody(input map[string]any, route WitAiRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func witaiRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func witaiPathValue(input map[string]any, name string) (string, error) {
	if err := witaiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func witaiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

const witAiAPIVersion = "20230215"

var witAiQueryMap = map[string]map[string]string{
	"wit_ai.analyze_message": {"text": "q", "topN": "n"},
	"wit_ai.detect_language": {"text": "q", "topN": "n"},
}

var witAiJSONQueryKeys = map[string][]string{
	"wit_ai.analyze_message": {"context", "dynamicEntities"},
}

var witAiRepeatedQueryKeys = map[string][]string{
	"wit_ai.list_utterances": {"intents", "traits", "entities"},
}

func witAiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func witAiRequiredString(input map[string]any, key string) (string, error) {
	value := providers.ProviderOptionalString(input, key)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	return value, nil
}

func witAiStringSlice(input map[string]any, key string, required bool) ([]string, error) {
	value, ok := input[key]
	if !ok || value == nil {
		if required {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		return nil, nil
	}
	return providers.ProviderStringSlice(value, key)
}

func witAiEntityBody(input map[string]any) (any, error) {
	name, err := witAiRequiredString(input, "name")
	if err != nil {
		return nil, err
	}
	roles, err := witAiStringSlice(input, "roles", true)
	if err != nil {
		return nil, err
	}
	lookups, err := witAiStringSlice(input, "lookups", false)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": name, "roles": roles}
	if len(lookups) > 0 {
		body["lookups"] = lookups
	}
	if keywords, ok := input["keywords"]; ok && keywords != nil {
		body["keywords"] = keywords
	}
	return body, nil
}

func witAiTraitBody(input map[string]any) (any, error) {
	name, err := witAiRequiredString(input, "name")
	if err != nil {
		return nil, err
	}
	values, ok := input["values"].([]any)
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "values must be a non-empty array.")
	}
	lookups, err := witAiStringSlice(input, "lookups", false)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": name, "values": values}
	if len(lookups) > 0 {
		body["lookups"] = lookups
	}
	if flag, ok, err := providers.OptionalBool(input, "mutuallyExclusive"); err == nil && ok {
		body["mutually_exclusive"] = flag
	} else if err != nil {
		return nil, err
	}
	return body, nil
}
