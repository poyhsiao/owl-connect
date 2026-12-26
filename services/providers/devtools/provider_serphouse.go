package devtools

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const serphouseBaseURL = "https://api.serphouse.com"

type serphouseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSerphouseExecutor() *serphouseExecutor {
	return &serphouseExecutor{client: http.DefaultClient, baseURL: serphouseBaseURL}
}

func (e *serphouseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SERPHouse", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"}
	var target string
	var body any
	var normalizer func(map[string]any) (any, error)

	switch req.ActionID {
	case "serphouse.account_info":
		target = e.baseURL + "/account/info"
		normalizer = serphouseAccountInfo
	case "serphouse.list_domains":
		target = e.baseURL + "/domain/list"
		normalizer = serphouseListDomains
	case "serphouse.list_languages":
		kind, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		target = e.baseURL + "/language/list/" + providers.JSEncode(kind)
		normalizer = serphouseListLanguages
	case "serphouse.search_locations":
		q, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		kind, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		query := url.Values{"q": {q}, "type": {kind}}
		target = e.baseURL + "/location/search?" + query.Encode()
		normalizer = serphouseSearchLocations
	case "serphouse.search_web":
		required := []string{"q", "domain", "lang", "device"}
		data := map[string]any{}
		for _, key := range required {
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			data[key] = value
		}
		data["serp_type"] = "web"
		for _, key := range []string{"loc", "date_range"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				data[key] = value
			}
		}
		for _, key := range []string{"loc_id", "verbatim", "gfilter", "page", "num_result"} {
			if value, ok, err := providers.ProviderOptionalNumber(input, key); err != nil {
				return nil, err
			} else if ok {
				data[key] = value
			}
		}
		target = e.baseURL + "/serp/live"
		headers["content-type"] = "application/json"
		body = map[string]any{"data": data}
		normalizer = serphouseSearchWeb
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(serphouseStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid JSON payload."), secret)
	}
	if providers.ProviderStringValue(record["status"]) == "error" {
		return nil, providers.ProviderRedactError(serphouseStatusError(0, record), secret)
	}
	out, err := normalizer(record)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func serphouseStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if object, ok := payload.(map[string]any); ok {
		if msg := providers.ProviderStringValue(object["msg"]); msg != "" {
			message = msg
		} else if errText := providers.ProviderStringValue(object["error"]); errText != "" {
			message = errText
		}
	}
	if message == "" {
		message = "SERPHouse request failed"
	}
	if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired || status == 0 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func serphouseEnvelope(record map[string]any) map[string]any {
	return map[string]any{
		"status": providers.ProviderStringValue(record["status"]),
		"msg":    providers.ProviderStringValue(record["msg"]),
	}
}

func serphouseResultRecord(record map[string]any, field string) (map[string]any, error) {
	results, _ := record["results"].(map[string]any)
	if results == nil {
		results = map[string]any{}
	}
	nested, _ := results[field].(map[string]any)
	if nested == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid %s payload.", field)
	}
	return nested, nil
}

func serphouseAccountInfo(record map[string]any) (any, error) {
	out := serphouseEnvelope(record)
	account, _ := record["results"].(map[string]any)
	if account == nil {
		account = map[string]any{}
	}
	clean := map[string]any{}
	for key, value := range account {
		if key != "api_key" {
			clean[key] = value
		}
	}
	out["account"] = clean
	return out, nil
}

func serphouseListDomains(record map[string]any) (any, error) {
	out := serphouseEnvelope(record)
	domains, err := providers.ProviderStringSlice(record["results"], "results")
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid domains payload.")
	}
	out["domains"] = domains
	return out, nil
}

func serphouseListLanguages(record map[string]any) (any, error) {
	out := serphouseEnvelope(record)
	results, ok := record["results"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid languages payload.")
	}
	for _, value := range results {
		if _, ok := value.(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid languages payload.")
		}
	}
	out["languages"] = results
	return out, nil
}

func serphouseSearchLocations(record map[string]any) (any, error) {
	out := serphouseEnvelope(record)
	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid locations payload.")
	}
	for _, item := range results {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SERPHouse returned an invalid locations payload.")
		}
	}
	out["locations"] = results
	return out, nil
}

func serphouseSearchWeb(record map[string]any) (any, error) {
	out := serphouseEnvelope(record)
	for _, key := range []string{"search_metadata", "search_parameters", "results"} {
		value, err := serphouseResultRecord(record, key)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}
